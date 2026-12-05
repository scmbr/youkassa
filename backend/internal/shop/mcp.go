package shop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// MCP uses Streamable HTTP. A client and its session belong to one store token.
type MCP struct {
	URL, Token  string
	Client      *http.Client
	mu          sync.Mutex
	session     string
	initialized bool
	tools       map[string]json.RawMessage
	seq         int
}

func (m *MCP) rpc(ctx context.Context, method string, params any, out any) error {
	m.seq++
	body := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	notification := strings.HasPrefix(method, "notifications/")
	if !notification {
		body["id"] = m.seq
	}
	b, e := json.Marshal(body)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", m.URL, bytes.NewReader(b))
	if e != nil {
		return ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+m.Token)
	if m.session != "" {
		req.Header.Set("Mcp-Session-Id", m.session)
	}
	if m.initialized {
		req.Header.Set("MCP-Protocol-Version", "2025-03-26")
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 408 {
			return ErrUnavailable
		}
		return fmt.Errorf("MCP HTTP %d", resp.StatusCode)
	}
	if v := resp.Header.Get("Mcp-Session-Id"); v != "" {
		m.session = v
	}
	if notification {
		return nil
	}
	var raw []byte
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 2<<20))
		scanner.Buffer(make([]byte, 4096), 2<<20)
		var data strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
			if line == "" && data.Len() > 0 {
				var env struct {
					ID int `json:"id"`
				}
				if json.Unmarshal([]byte(data.String()), &env) == nil && env.ID == m.seq {
					raw = []byte(data.String())
					break
				}
				data.Reset()
			}
		}
		if len(raw) == 0 {
			return errors.New("MCP stream ended without response")
		}
	} else {
		raw, e = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if e != nil {
			return e
		}
	}
	var envelope struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if e = json.Unmarshal(raw, &envelope); e != nil {
		return e
	}
	if envelope.ID != m.seq {
		return errors.New("MCP response ID mismatch")
	}
	if len(envelope.Error) > 0 && string(envelope.Error) != "null" {
		var rpcError struct {
			Code int `json:"code"`
		}
		if json.Unmarshal(envelope.Error, &rpcError) == nil && (rpcError.Code == -32601 || rpcError.Code == -32602) {
			return ErrUnavailable
		}
		return errors.New("MCP operation outcome not established")
	}
	return json.Unmarshal(envelope.Result, out)
}
func (m *MCP) ready(ctx context.Context) error {
	if m.Token == "" || m.URL == "" {
		return ErrUnavailable
	}
	if m.initialized {
		return nil
	}
	var init struct {
		Protocol string `json:"protocolVersion"`
	}
	if e := m.rpc(ctx, "initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "soberu", "version": "0.1.0"}}, &init); e != nil {
		return e
	}
	if init.Protocol != "2025-03-26" {
		return errors.New("unsupported MCP protocol")
	}
	if e := m.rpc(ctx, "notifications/initialized", map[string]any{}, nil); e != nil {
		return e
	}
	m.tools = map[string]json.RawMessage{}
	cursor := ""
	for page := 0; page < 20; page++ {
		var list struct {
			Tools []struct {
				Name   string          `json:"name"`
				Schema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
			Next string `json:"nextCursor"`
		}
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if e := m.rpc(ctx, "tools/list", params, &list); e != nil {
			return e
		}
		for _, t := range list.Tools {
			m.tools[t.Name] = t.Schema
		}
		cursor = list.Next
		if cursor == "" {
			break
		}
		if page == 19 {
			return errors.New("too many tool pages")
		}
	}
	// Fail closed on incompatible live schemas rather than guessing arguments.
	for name, fields := range map[string][]string{"create_payment": {"amount"}, "get_payment": {"id"}} {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if json.Unmarshal(m.tools[name], &schema) != nil {
			return ErrUnavailable
		}
		for _, f := range fields {
			if schema.Properties[f] == nil {
				return ErrUnavailable
			}
		}
		for _, f := range schema.Required {
			if (name == "create_payment" && f != "amount" && f != "description") || (name == "get_payment" && f != "id") {
				return ErrUnavailable
			}
		}
	}
	m.initialized = true
	return nil
}
func (m *MCP) Ready(ctx context.Context) error { m.mu.Lock(); defer m.mu.Unlock(); return m.ready(ctx) }
func (m *MCP) Tools(ctx context.Context) (map[string]json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.ready(ctx); e != nil {
		return nil, e
	}
	out := map[string]json.RawMessage{}
	for k, v := range m.tools {
		out[k] = v
	}
	return out, nil
}
func (m *MCP) call(ctx context.Context, name string, args any) (Payment, error) {
	var p Payment
	var result struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if e := m.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &result); e != nil {
		return p, e
	}
	// Tool errors do not establish whether an upstream create took effect.
	if result.IsError {
		var details []string
		for _, part := range result.Content {
			if part.Type == "text" {
				details = append(details, part.Text)
			}
		}
		detail := strings.Join(details, " ")
		if m.Token != "" {
			detail = strings.ReplaceAll(detail, m.Token, "[REDACTED]")
		}
		if len(detail) > 600 {
			detail = detail[:600]
		}
		if detail == "invalid_request" || strings.HasPrefix(detail, "invalid_request ") {
			return p, fmt.Errorf("%w: %s", ErrUnavailable, detail)
		}
		return p, fmt.Errorf("MCP tool reported error: %s", detail)
	}
	if len(result.Structured) > 0 && json.Unmarshal(result.Structured, &p) == nil && p.ID != "" {
		return p, nil
	}
	for _, c := range result.Content {
		if c.Type == "text" && json.Unmarshal([]byte(c.Text), &p) == nil && p.ID != "" {
			return p, nil
		}
	}
	return p, errors.New("MCP payment response not recognized")
}
func (m *MCP) Create(ctx context.Context, amount int64, reference string) (Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.ready(ctx); e != nil {
		return Payment{}, ErrUnavailable
	}
	return m.call(ctx, "create_payment", map[string]any{"amount": map[string]string{"value": AmountValue(amount), "currency": "RUB"}, "description": "soberu " + reference})
}
func (m *MCP) Get(ctx context.Context, id string) (Payment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.ready(ctx); e != nil {
		return Payment{}, e
	}
	return m.call(ctx, "get_payment", map[string]string{"id": id})
}
