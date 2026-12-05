package shop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, code, message string) {
	respond(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		failure(w, 400, "invalid_request", "Проверьте данные запроса.")
		return false
	}
	return true
}
func changed(w http.ResponseWriter, c *Cart) {
	changedWithMessage(w, c, "Корзина изменилась. Подтвердите новую версию.")
}
func (s *Server) persist(w http.ResponseWriter) bool {
	if s.save() != nil {
		failure(w, 503, "unavailable", "Хранилище недоступно.")
		return false
	}
	return true
}
func attemptResponse(w http.ResponseWriter, a *Attempt) {
	if a.Rejected {
		failure(w, 503, "unavailable", "Провайдер отклонил создание платежа.")
		return
	}
	status := 200
	if a.Checkout.Status == "creating" || a.Checkout.Status == "unknown" {
		status = 202
	}
	respond(w, status, a.Checkout)
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "admin" && parts[3] == "stores" {
		s.owner(w, r, parts)
		return
	}
	if len(parts) < 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "stores" {
		failure(w, 404, "not_found", "Не найдено.")
		return
	}
	store := parts[3]
	if len(parts) == 5 && parts[4] == "config" && r.Method == http.MethodGet {
		s.publicConfig(w, r, store)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.poisoned {
		failure(w, 503, "unavailable", "Хранилище недоступно.")
		return
	}
	products, err := s.loadProducts(r.Context(), store)
	if err != nil {
		merchantError(w, err)
		return
	}
	isMessage := len(parts) == 5 && parts[4] == "messages" && r.Method == http.MethodPost
	sid := r.Header.Get("X-Session-ID")
	session := s.sessions[sid]
	if sid != "" && (session == nil || time.Now().After(session.Expires)) {
		failure(w, 401, "unauthorized", "Сессия истекла.")
		return
	}
	if session != nil && session.Store != store {
		failure(w, 404, "not_found", "Не найдено.")
		return
	}
	if session == nil && !isMessage {
		failure(w, 401, "unauthorized", "Нужна сессия.")
		return
	}
	if isMessage {
		var req struct {
			Text string `json:"text"`
		}
		if !decode(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Text) == "" || len(req.Text) > 8000 {
			failure(w, 400, "invalid_request", "Введите сообщение.")
			return
		}
		if session == nil {
			session = &Session{ID: id("sess_"), Store: store, Expires: time.Now().Add(24 * time.Hour), Attempts: map[string]*Attempt{}}
			s.sessions[session.ID] = session
		}
		history := append(append([]Turn{}, session.History...), Turn{"user", req.Text})
		// The lock serializes turns and cart edits, including concurrent confirmations.
		proposal, err := s.advisor.Select(r.Context(), products, history, session.Budget)
		if err != nil {
			failure(w, 503, "unavailable", "Подбор недоступен. Проверьте настройки LLM.")
			return
		}
		if proposal.Budget < 0 || proposal.Budget > 1000000000 {
			failure(w, 503, "unavailable", "Некорректный ответ модели.")
			return
		}
		budget := session.Budget
		if proposal.Budget > 0 {
			budget = proposal.Budget
		}
		var cart *Cart
		switch proposal.Kind {
		case "proposal":
			c, err := price(products, proposal.Items)
			if err != nil || len(c.Items) == 0 || budget == 0 || c.Total > budget {
				failure(w, 503, "unavailable", "Модель предложила недопустимую корзину.")
				return
			}
			c.ID = id("cart_")
			c.Version = 1
			if session.Cart != nil {
				c.ID = session.Cart.ID
				c.Version = session.Cart.Version
				if !equal(c, *session.Cart) {
					c.Version++
				}
			}
			session.Cart = &c
			cart = &c
		case "clarification", "no_match":
		default:
			failure(w, 503, "unavailable", "Некорректный ответ модели.")
			return
		}
		session.Budget = budget
		session.History = append(history, Turn{"assistant", proposal.Reply})
		if len(session.History) > 20 {
			session.History = session.History[len(session.History)-20:]
		}
		if !s.persist(w) {
			return
		}
		respond(w, 200, map[string]any{"session_id": session.ID, "kind": proposal.Kind, "reply": proposal.Reply, "cart": cart})
		return
	}
	if len(parts) == 6 && parts[4] == "checkouts" && r.Method == http.MethodGet {
		a := session.Attempts[parts[5]]
		if a == nil {
			failure(w, 404, "not_found", "Платёж не найден.")
			return
		}
		if a.PaymentID == "" {
			attemptResponse(w, a)
			return
		}
		p, err := s.paymentProvider(r.Context(), store)
		if err != nil || p == nil {
			failure(w, 503, "unavailable", "MCP магазина не настроен.")
			return
		}
		payment, err := p.Get(r.Context(), a.PaymentID)
		if err != nil {
			failure(w, 503, "unavailable", "Не удалось проверить платёж.")
			return
		}
		applyPayment(a, payment)
		if !s.persist(w) {
			return
		}
		respond(w, 200, a.Checkout)
		return
	}
	if (len(parts) != 6 && len(parts) != 7) || parts[4] != "carts" || session.Cart == nil || session.Cart.ID != parts[5] {
		failure(w, 404, "not_found", "Корзина не найдена.")
		return
	}
	c := session.Cart
	if len(parts) == 6 && r.Method == http.MethodPut {
		var req struct {
			Version int         `json:"version"`
			Items   []Selection `json:"items"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.Version < 1 || req.Items == nil {
			failure(w, 400, "invalid_request", "Нужны версия и состав корзины.")
			return
		}
		if req.Version != c.Version {
			changed(w, c)
			return
		}
		next, err := price(products, req.Items)
		if err != nil {
			failure(w, 400, "invalid_request", "Проверьте наличие и количество товаров.")
			return
		}
		next.ID = c.ID
		next.Version = c.Version
		if !equal(next, *c) {
			next.Version++
		}
		session.Cart = &next
		if !s.persist(w) {
			return
		}
		respond(w, 200, next)
		return
	}
	if len(parts) != 7 || parts[6] != "confirm" || r.Method != http.MethodPost {
		failure(w, 404, "not_found", "Не найдено.")
		return
	}
	var req struct {
		Version int `json:"version"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Version < 1 {
		failure(w, 400, "invalid_request", "Нужна версия корзины.")
		return
	}
	for _, a := range session.Attempts {
		if a.CartID == c.ID && a.Version == req.Version {
			attemptResponse(w, a)
			return
		}
	}
	if req.Version != c.Version {
		changed(w, c)
		return
	}
	next, changeMessage := s.refreshCart(r.Context(), session, products)
	if !equal(next, *c) {
		next.ID = c.ID
		next.Version = c.Version + 1
		session.Cart = &next
		if !s.persist(w) {
			return
		}
		if changeMessage == "" {
			changeMessage = "Корзина изменилась. Подтвердите новую версию."
		}
		changedWithMessage(w, &next, changeMessage)
		return
	}
	if c.Total <= 0 {
		failure(w, 400, "invalid_request", "Нельзя оплатить пустую корзину.")
		return
	}
	// An unresolved attempt also blocks creation for a newer cart version.
	for _, a := range session.Attempts {
		if a.Checkout.Status == "creating" || a.Checkout.Status == "unknown" {
			attemptResponse(w, a)
			return
		}
	}
	p, err := s.paymentProvider(r.Context(), store)
	if err != nil || p == nil || p.Ready(r.Context()) != nil {
		failure(w, 503, "unavailable", "MCP магазина не настроен или недоступен.")
		return
	}
	a := &Attempt{CreatedAt: time.Now().UTC(), Checkout: Checkout{ID: id("checkout_"), Status: "creating", Amount: c.Total, Currency: "RUB"}, CartID: c.ID, Version: c.Version}
	session.Attempts[a.Checkout.ID] = a
	if !s.persist(w) {
		return
	}
	// Persist the attempt before sending anything. Unlock to let duplicate requests
	// observe 'creating' while the provider processes the one creation call.
	s.mu.Unlock()
	payment, err := p.Create(r.Context(), a.Checkout.Amount, a.Checkout.ID)
	s.mu.Lock()
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			a.Rejected = true
			a.Checkout.Status = "canceled"
		} else {
			a.Checkout.Status = "unknown"
		}
	} else {
		a.PaymentID = payment.ID
		applyPayment(a, payment)
	}
	if !s.persist(w) {
		return
	}
	attemptResponse(w, a)
}
func applyPayment(a *Attempt, p Payment) {
	a.Checkout.Status = "unknown"
	a.Checkout.URL = nil
	expected := fmt.Sprintf("%d.%02d", a.Checkout.Amount/100, a.Checkout.Amount%100)
	if p.ID == "" || p.ID != a.PaymentID || p.Amount.Currency != "RUB" || p.Amount.Value != expected {
		return
	}
	switch p.Status {
	case "succeeded":
		a.Checkout.Status = "paid"
	case "canceled":
		a.Checkout.Status = "canceled"
	case "pending", "waiting_for_capture":
		a.Checkout.Status = "pending"
		if strings.HasPrefix(p.URL, "https://") {
			u := p.URL
			a.Checkout.URL = &u
		}
	}
}

// AmountValue converts an integer amount without floating point arithmetic.
func AmountValue(amount int64) string {
	return strconv.FormatInt(amount/100, 10) + fmt.Sprintf(".%02d", amount%100)
}

func changedWithMessage(w http.ResponseWriter, c *Cart, message string) {
	respond(w, 409, map[string]any{"error": map[string]string{"code": "cart_changed", "message": message}, "cart": c})
}
