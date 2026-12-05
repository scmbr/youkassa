package shop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProvider struct {
	calls   atomic.Int32
	result  Payment
	err     error
	entered chan struct{}
	release chan struct{}
}

func (f *fakeProvider) Ready(context.Context) error { return nil }
func (f *fakeProvider) Create(ctx context.Context, n int64, ref string) (Payment, error) {
	f.calls.Add(1)
	if f.entered != nil {
		close(f.entered)
		<-f.release
	}
	return f.result, f.err
}
func (f *fakeProvider) Get(context.Context, string) (Payment, error) { return f.result, f.err }
func payment(status string, amount int64) Payment {
	var p Payment
	p.ID = "provider-1"
	p.Status = status
	p.Amount.Value = AmountValue(amount)
	p.Amount.Currency = "RUB"
	p.URL = "https://pay.example/test"
	return p
}
func setup(t *testing.T, f *fakeProvider) (*Server, *[]Product) {
	t.Helper()
	ps := []Product{{"tea-set", "Tea", 225000, 20}, {"card", "Card", 20000, 100}}
	loader := func() (map[string][]Product, error) {
		return map[string][]Product{"gifts-demo": ps, "craft-demo": {{"clay", "Clay", 160000, 15}}}, nil
	}
	s, e := New(filepath.Join(t.TempDir(), "state.json"), loader, map[string]Provider{"gifts-demo": f}, DemoAdvisor{})
	if e != nil {
		t.Fatal(e)
	}
	return s, &ps
}
func request(s *Server, method, path, sid, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/stores/"+path, strings.NewReader(body))
	if sid != "" {
		r.Header.Set("X-Session-ID", sid)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func start(t *testing.T, s *Server) (string, Cart) {
	t.Helper()
	w := request(s, "POST", "gifts-demo/messages", "", `{"text":"Подарок до 2500 рублей"}`)
	if w.Code != 200 {
		t.Fatalf("start %d %s", w.Code, w.Body)
	}
	var response struct {
		Session string `json:"session_id"`
		Cart    Cart   `json:"cart"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &response); e != nil {
		t.Fatal(e)
	}
	if response.Cart.Total != 245000 {
		t.Fatal(response.Cart)
	}
	return response.Session, response.Cart
}
func confirm(s *Server, sid string, c Cart) *httptest.ResponseRecorder {
	return request(s, "POST", "gifts-demo/carts/"+c.ID+"/confirm", sid, fmt.Sprintf(`{"version":%d}`, c.Version))
}
func checkout(t *testing.T, w *httptest.ResponseRecorder) Checkout {
	t.Helper()
	var c Checkout
	if e := json.Unmarshal(w.Body.Bytes(), &c); e != nil {
		t.Fatal(e)
	}
	return c
}
func TestVersionedCheckout(t *testing.T) {
	f := &fakeProvider{result: payment("pending", 245000)}
	s, ps := setup(t, f)
	sid, c := start(t, s)
	w := request(s, "PUT", "gifts-demo/carts/"+c.ID, sid, `{"version":1,"items":[{"sku":"tea-set","quantity":1}]}`)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	var next Cart
	_ = json.Unmarshal(w.Body.Bytes(), &next)
	if next.Version != 2 || next.Total != 225000 {
		t.Fatal(next)
	}
	if w = confirm(s, sid, c); w.Code != 409 {
		t.Fatal(w.Code)
	}
	f.result = payment("pending", 225000)
	first := confirm(s, sid, next)
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body)
	}
	co := checkout(t, first)
	other, _ := start(t, s)
	(*ps)[0].Price = 230000
	if w = confirm(s, sid, next); w.Code != 200 || checkout(t, w).ID != co.ID {
		t.Fatal(w.Code, w.Body)
	}
	if f.calls.Load() != 1 {
		t.Fatal("duplicate creation")
	}
	if w = request(s, "GET", "gifts-demo/checkouts/"+co.ID, other, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w = request(s, "GET", "craft-demo/checkouts/"+co.ID, sid, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w = request(s, "GET", "gifts-demo/checkouts/"+co.ID, "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	f.result = payment("succeeded", 225000)
	if w = request(s, "GET", "gifts-demo/checkouts/"+co.ID, sid, ""); checkout(t, w).Status != "paid" {
		t.Fatal(w.Body)
	}
	f.result.Amount.Value = "1.00"
	if w = request(s, "GET", "gifts-demo/checkouts/"+co.ID, sid, ""); checkout(t, w).Status != "unknown" {
		t.Fatal(w.Body)
	}
}
func TestPriceAndStockRequireConsent(t *testing.T) {
	for _, change := range []string{"price", "stock", "over_budget"} {
		t.Run(change, func(t *testing.T) {
			f := &fakeProvider{}
			s, ps := setup(t, f)
			sid, c := start(t, s)
			switch change {
			case "price":
				(*ps)[0].Price = 230000
			case "stock":
				(*ps)[0].Stock = 0
			case "over_budget":
				(*ps)[0].Price = 300000
			}
			w := confirm(s, sid, c)
			if w.Code != 409 || f.calls.Load() != 0 {
				t.Fatal(w.Code, w.Body)
			}
			var body struct {
				Cart Cart `json:"cart"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if body.Cart.Version != 2 || body.Cart.Total > 250000 {
				t.Fatal(body.Cart)
			}
		})
	}
}
func TestUnknownSurvivesRestart(t *testing.T) {
	f := &fakeProvider{err: errors.New("timeout")}
	s, _ := setup(t, f)
	sid, c := start(t, s)
	w := confirm(s, sid, c)
	if w.Code != 202 || checkout(t, w).Status != "unknown" {
		t.Fatal(w.Code, w.Body)
	}
	co := checkout(t, w)
	reloaded, e := New(s.statePath, s.catalog, s.providers, s.advisor)
	if e != nil {
		t.Fatal(e)
	}
	w = confirm(reloaded, sid, c)
	if w.Code != 202 || checkout(t, w).ID != co.ID || f.calls.Load() != 1 {
		t.Fatal(w.Code, w.Body)
	}
}
func TestConcurrentConfirm(t *testing.T) {
	f := &fakeProvider{result: payment("pending", 245000), entered: make(chan struct{}), release: make(chan struct{})}
	s, _ := setup(t, f)
	sid, c := start(t, s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- confirm(s, sid, c) }()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("create not entered")
	}
	w := confirm(s, sid, c)
	if w.Code != 202 || checkout(t, w).Status != "creating" {
		t.Fatal(w.Code, w.Body)
	}
	co := checkout(t, w)
	close(f.release)
	first := <-done
	if first.Code != 200 || checkout(t, first).ID != co.ID || f.calls.Load() != 1 {
		t.Fatal(first.Code, first.Body)
	}
}
func TestValidationAndClarification(t *testing.T) {
	s, _ := setup(t, &fakeProvider{})
	w := request(s, "POST", "gifts-demo/messages", "", `{"text":"подарок"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cart":null`) {
		t.Fatal(w.Body)
	}
	sid, c := start(t, s)
	for _, body := range []string{`{"version":1,"items":[{"sku":"tea-set","quantity":-1}]}`, `{"version":1,"items":[{"sku":"fake","quantity":1}]}`, `{"version":1,"items":null}`, `{"version":1,"items":[],"total_minor":1}`, `{"version":1,"items":[]} {}`} {
		w = request(s, "PUT", "gifts-demo/carts/"+c.ID, sid, body)
		if w.Code != 400 {
			t.Fatal(body, w.Code, w.Body)
		}
	}
	w = request(s, "PUT", "gifts-demo/carts/"+c.ID, sid, `{"version":1,"items":[]}`)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	c.Version = 2
	if w = confirm(s, sid, c); w.Code != 400 {
		t.Fatal(w.Code, w.Body)
	}
}
func TestPaymentVerification(t *testing.T) {
	for _, field := range []string{"id", "amount", "currency", "status"} {
		t.Run(field, func(t *testing.T) {
			a := &Attempt{Checkout: Checkout{Amount: 245000}, PaymentID: "provider-1"}
			p := payment("succeeded", 245000)
			switch field {
			case "id":
				p.ID = "other"
			case "amount":
				p.Amount.Value = "1.00"
			case "currency":
				p.Amount.Currency = "USD"
			case "status":
				p.Status = "pending"
			}
			applyPayment(a, p)
			if a.Checkout.Status == "paid" {
				t.Fatal(field)
			}
		})
	}
}
func TestMCPProtocol(t *testing.T) {
	var creates int
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("auth")
		}
		var req struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
		}
		methods = append(methods, req.Method)
		var result any
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "test-session")
			result = map[string]string{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "create_payment", "inputSchema": map[string]any{"properties": map[string]any{"amount": map[string]string{"type": "object"}}}}, map[string]any{"name": "get_payment", "inputSchema": map[string]any{"properties": map[string]any{"id": map[string]string{"type": "string"}}}}}}
		case "tools/call":
			var call struct {
				Name string                     `json:"name"`
				Args map[string]json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &call)
			if call.Name == "create_payment" {
				creates++
				var amount struct {
					Value string `json:"value"`
				}
				_ = json.Unmarshal(call.Args["amount"], &amount)
				if amount.Value != "2450.00" {
					t.Error(amount)
				}
			} else if string(call.Args["id"]) != `"provider-1"` {
				t.Error("get must use id")
			}
			p, _ := json.Marshal(payment("pending", 245000))
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": string(p)}}}
		default:
			t.Errorf("unexpected %s", req.Method)
		}
		if req.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "test-session" {
			t.Error("missing session")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
	}))
	defer srv.Close()
	m := &MCP{URL: srv.URL, Token: "test-token"}
	if e := m.Ready(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e := m.Create(context.Background(), 245000, "checkout"); e != nil {
		t.Fatal(e)
	}
	if _, e := m.Get(context.Background(), "provider-1"); e != nil {
		t.Fatal(e)
	}
	if creates != 1 || strings.Join(methods, ",") != "initialize,notifications/initialized,tools/list,tools/call,tools/call" {
		t.Fatal(methods)
	}
}

func TestLLMAdapter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer key" {
			t.Error("LLM configuration")
		}
		var req struct {
			Messages []Turn `json:"messages"`
		}
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
		}
		if len(req.Messages) < 2 || !strings.Contains(req.Messages[0].Content, "225000") {
			t.Error("catalog missing")
		}
		respond(w, 200, map[string]any{"choices": []any{map[string]any{"message": Turn{"assistant", `{"kind":"proposal","reply":"Чай подходит коллеге","budget_minor":250000,"items":[{"sku":"tea-set","quantity":1}]}`}}}})
	}))
	defer srv.Close()
	l := &LLM{URL: srv.URL + "/v1", Key: "key", Model: "model"}
	p, e := l.Select(context.Background(), []Product{{"tea-set", "Tea", 225000, 20}}, []Turn{{"user", "Подарок коллеге до 2500 рублей"}}, 0)
	if e != nil || p.Kind != "proposal" || p.Budget != 250000 {
		t.Fatal(p, e)
	}
}
func TestUnavailableIsNotDemo(t *testing.T) {
	s, _ := setup(t, &fakeProvider{})
	s.advisor = &LLM{}
	w := request(s, "POST", "gifts-demo/messages", "", `{"text":"Подарок до 2500 рублей"}`)
	if w.Code != 503 || strings.Contains(w.Body.String(), "ДЕМО") {
		t.Fatal(w.Code, w.Body)
	}
	s.advisor = DemoAdvisor{}
	sid, c := start(t, s)
	s.providers = map[string]Provider{}
	if w = confirm(s, sid, c); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
}
func TestCreatingRestartAndPersistenceFailure(t *testing.T) {
	f := &fakeProvider{}
	s, _ := setup(t, f)
	sid, c := start(t, s)
	a := &Attempt{Checkout: Checkout{ID: "checkout_saved", Status: "creating", Amount: c.Total, Currency: "RUB"}, CartID: c.ID, Version: c.Version}
	s.sessions[sid].Attempts[a.Checkout.ID] = a
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	reloaded, e := New(s.statePath, s.catalog, s.providers, s.advisor)
	if e != nil {
		t.Fatal(e)
	}
	w := confirm(reloaded, sid, c)
	if w.Code != 202 || checkout(t, w).Status != "unknown" || f.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	s2, _ := setup(t, f)
	sid2, c2 := start(t, s2)
	s2.statePath = filepath.Join(s2.statePath, "impossible")
	if w = confirm(s2, sid2, c2); w.Code != 503 || f.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
}

type fixedAdvisor struct{ proposal Proposal }

func (f fixedAdvisor) Select(context.Context, []Product, []Turn, int64) (Proposal, error) {
	return f.proposal, nil
}
func TestUntrustedModelSelection(t *testing.T) {
	for _, items := range [][]Selection{{{"made-up", 1}}, {{"tea-set", -1}}, {{"tea-set", 2}}, {{"tea-set", 1}, {"tea-set", 1}}} {
		s, _ := setup(t, &fakeProvider{})
		s.advisor = fixedAdvisor{Proposal{Kind: "proposal", Reply: "Предложение", Budget: 250000, Items: items}}
		w := request(s, "POST", "gifts-demo/messages", "", `{"text":"Подарок до 2500 рублей"}`)
		if w.Code != 503 {
			t.Fatal(items, w.Code, w.Body)
		}
	}
}
func TestSecondStoreAndSessionExpiry(t *testing.T) {
	s, _ := setup(t, &fakeProvider{})
	w := request(s, "POST", "craft-demo/messages", "", `{"text":"Набор до 2500 рублей"}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var response struct {
		Session string `json:"session_id"`
		Cart    Cart   `json:"cart"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &response); e != nil {
		t.Fatal(e)
	}
	if response.Cart.Total != 160000 || response.Cart.Items[0].SKU != "clay" {
		t.Fatal(response.Cart)
	}
	s.sessions[response.Session].Expires = time.Now().Add(-time.Second)
	w = request(s, "PUT", "craft-demo/carts/"+response.Cart.ID, response.Session, `{"version":1,"items":[]}`)
	if w.Code != 401 {
		t.Fatal(w.Code, w.Body)
	}
}
