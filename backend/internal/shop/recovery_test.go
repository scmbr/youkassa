package shop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type recoveryAdvisor struct {
	proposal    Proposal
	err         error
	seenBudget  int64
	seenHistory []Turn
}

func (a *recoveryAdvisor) Select(_ context.Context, _ []Product, history []Turn, budget int64) (Proposal, error) {
	a.seenBudget = budget
	a.seenHistory = history
	return a.proposal, a.err
}
func TestPriceRiseReplacementRequiresNewConsent(t *testing.T) {
	f := &fakeProvider{result: payment("pending", 230000)}
	s, ps := setup(t, f)
	sid, c := start(t, s)
	*ps = append(*ps, Product{"coffee-set", "Coffee", 230000, 10})
	(*ps)[0].Price = 300000
	advisor := &recoveryAdvisor{proposal: Proposal{Kind: "proposal", Reply: "Вместо чая предлагаю кофе.", Budget: 250000, Items: []Selection{{"coffee-set", 1}}}}
	s.advisor = advisor
	w := confirm(s, sid, c)
	if w.Code != 409 || f.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	var response struct {
		Cart  Cart                           `json:"cart"`
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Cart.Version != 2 || response.Cart.Total != 230000 || response.Cart.Items[0].SKU != "coffee-set" || !strings.Contains(response.Error.Message, "замена") {
		t.Fatal(w.Body)
	}
	if advisor.seenBudget != 250000 || s.sessions[sid].Budget != 250000 || len(advisor.seenHistory) < 3 {
		t.Fatal("budget or dialogue was not retained")
	}
	if w = confirm(s, sid, c); w.Code != 409 || f.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	first := confirm(s, sid, response.Cart)
	if first.Code != 200 || f.calls.Load() != 1 {
		t.Fatal(first.Code, first.Body)
	}
	repeat := confirm(s, sid, response.Cart)
	if repeat.Code != 200 || checkout(t, repeat).ID != checkout(t, first).ID || f.calls.Load() != 1 {
		t.Fatal(repeat.Code, repeat.Body)
	}
}
func TestNoReplacementOutcome(t *testing.T) {
	for _, withinBudget := range []bool{false, true} {
		t.Run(map[bool]string{false: "over_budget", true: "within_budget"}[withinBudget], func(t *testing.T) {
			f := &fakeProvider{}
			s, ps := setup(t, f)
			sid, c := start(t, s)
			(*ps)[0].Price = 300000
			if withinBudget {
				(*ps)[0].Price = 230000
			}
			s.advisor = &recoveryAdvisor{proposal: Proposal{Kind: "no_match", Reply: "Подходящей замены нет."}}
			w := confirm(s, sid, c)
			if w.Code != 409 || !strings.Contains(w.Body.String(), "замены в рамках сохранённого бюджета не найдено") || f.calls.Load() != 0 {
				t.Fatal(w.Code, w.Body)
			}
			var response struct {
				Cart Cart `json:"cart"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &response)
			if response.Cart.Version != 2 {
				t.Fatal(response.Cart)
			}
			if !withinBudget {
				if len(response.Cart.Items) != 0 || response.Cart.Total != 0 {
					t.Fatal(response.Cart)
				}
				if w = confirm(s, sid, response.Cart); w.Code != 400 {
					t.Fatal(w.Code, w.Body)
				}
			} else if response.Cart.Total != 250000 {
				t.Fatal(response.Cart)
			}
		})
	}
}
func TestInvalidReplacementCannotRaiseBudget(t *testing.T) {
	for name, proposal := range map[string]Proposal{
		"raises_budget":    {Kind: "proposal", Budget: 500000, Items: []Selection{{"coffee-set", 1}}},
		"too_expensive":    {Kind: "proposal", Budget: 250000, Items: []Selection{{"coffee-set", 2}}},
		"invented_sku":     {Kind: "proposal", Items: []Selection{{"invented", 1}}},
		"same_composition": {Kind: "proposal", Items: []Selection{{"tea-set", 1}, {"card", 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeProvider{}
			s, ps := setup(t, f)
			sid, c := start(t, s)
			*ps = append(*ps, Product{"coffee-set", "Coffee", 230000, 10})
			(*ps)[0].Price = 300000
			s.advisor = &recoveryAdvisor{proposal: proposal}
			w := confirm(s, sid, c)
			if w.Code != 409 || s.sessions[sid].Budget != 250000 || s.sessions[sid].Cart.Total != 0 || f.calls.Load() != 0 {
				t.Fatal(w.Code, w.Body)
			}
		})
	}
}
func TestReplacementAdvisorFailure(t *testing.T) {
	f := &fakeProvider{}
	s, ps := setup(t, f)
	sid, c := start(t, s)
	(*ps)[0].Price = 300000
	s.advisor = &recoveryAdvisor{err: errors.New("offline")}
	w := confirm(s, sid, c)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "временно недоступен") || f.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
}
func TestCompatibleLLMWithoutKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/local/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Error("local unauthenticated configuration ignored")
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "local-model" {
			t.Error("wrong local model")
		}
		respond(w, 200, map[string]any{"choices": []any{map[string]any{"message": Turn{"assistant", `{"kind":"no_match","reply":"Нет товаров","budget_minor":250000,"items":[]}`}}}})
	}))
	defer srv.Close()
	advisor := &LLM{URL: srv.URL + "/local/v1/", Model: "local-model"}
	proposal, err := advisor.Select(context.Background(), nil, []Turn{{"user", "Подарок до 2500 рублей"}}, 250000)
	if err != nil || proposal.Kind != "no_match" {
		t.Fatal(proposal, err)
	}
}
func TestMCPReceiptRejectionAndTokenRedaction(t *testing.T) {
	for _, reason := range []string{"invalid_request Receipt is missing or illegal receipt", "upstream timeout"} {
		t.Run(reason, func(t *testing.T) {
			const token = "fixture-private-token"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID int `json:"id"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				respond(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"isError": true, "content": []any{map[string]string{"type": "text", "text": reason + " " + token}}}})
			}))
			defer srv.Close()
			m := &MCP{URL: srv.URL, Token: token, initialized: true}
			_, err := m.Create(context.Background(), 100, "test")
			if err == nil || strings.Contains(err.Error(), token) {
				t.Fatal("missing error or leaked token")
			}
			if errors.Is(err, ErrUnavailable) != strings.HasPrefix(reason, "invalid_request") {
				t.Fatal("wrong certainty classification", err)
			}
		})
	}
}
