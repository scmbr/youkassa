package shop

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresStoreOnboarding(t *testing.T) {
	dsn := os.Getenv("SOBERU_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SOBERU_TEST_DATABASE_URL to run real PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid PostgreSQL test DSN")
	}
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	schema := id("soberu_test_")
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg.RuntimeParams["search_path"] = schema
	tenantDB := stdlib.OpenDB(*cfg)
	defer tenantDB.Close()

	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-merchant-token" {
			w.WriteHeader(401)
			return
		}
		var req struct {
			ID     int
			Method string
			Params struct{ Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]string{"protocolVersion": "2025-03-26"}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = json.RawMessage(`{"tools":[{"name":"create_payment","inputSchema":{"properties":{"amount":{}}}},{"name":"get_payment","inputSchema":{"properties":{"id":{}}}}]}`)
		case "tools/call":
			status := "pending"
			if req.Params.Name == "get_payment" {
				status = "succeeded"
			}
			result = map[string]any{"structuredContent": map[string]any{
				"id": "pay-fixture", "status": status, "confirmation_url": "https://example.test/checkout",
				"amount": map[string]string{"value": "1000.00", "currency": "RUB"},
			}}
		default:
			t.Errorf("unexpected MCP method %s", req.Method)
			w.WriteHeader(400)
			return
		}
		respond(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer mcp.Close()

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	open := func() (*Server, *Postgres) {
		t.Helper()
		p, err := OpenPostgres(ctx, tenantDB, key)
		if err != nil {
			t.Fatal(err)
		}
		server, err := New("", nil, nil, DemoAdvisor{})
		if err != nil {
			t.Fatal(err)
		}
		if err := server.EnableOnboarding(ctx, p, "test-operator-key", mcp.URL, nil); err != nil {
			t.Fatal(err)
		}
		return server, p
	}
	server, p := open()
	call := func(method, path, auth, session, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", auth)
		req.Header.Set("X-Session-ID", session)
		server.ServeHTTP(rr, req)
		if rr.Code != status || strings.Contains(rr.Body.String(), "fixture-merchant-token") {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rr.Code, status, rr.Body.String())
		}
		return rr
	}
	const auth = "Bearer test-operator-key"
	const store = `{"store_id":"new-gift","name":"Новая витрина"}`
	const list = "admin/stores"
	call(http.MethodGet, list, "", "", "", 401)
	call(http.MethodPost, list, auth, "", store, 201)
	call(http.MethodPost, list, auth, "", store, 409)
	call(http.MethodPost, list, auth, "", strings.ReplaceAll(store, "new-gift", "other-shop"), 201)
	call(http.MethodPut, list+"/new-gift/catalog", auth, "", `{"products":[{"sku":"tea","title":"Чай","unit_price_minor":100000,"stock":3}]}`, 204)
	call(http.MethodPut, list+"/new-gift/payment-connection", auth, "", `{"token":"wrong-token"}`, 422)
	call(http.MethodPut, list+"/new-gift/payment-connection", auth, "", `{"token":"fixture-merchant-token"}`, 204)
	call(http.MethodPut, list+"/new-gift/payment-connection", auth, "", `{"token":"fixture-merchant-token"}`, 409)
	rr := call(http.MethodGet, "stores/other-shop/config", "", "", "", 200)
	if !strings.Contains(rr.Body.String(), `"products":[]`) {
		t.Fatalf("cross-store catalog disclosed: %s", rr.Body.String())
	}
	var sealed []byte
	if err := tenantDB.QueryRowContext(ctx, "SELECT sealed_token FROM payment_connections WHERE store_id='new-gift'").Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("fixture-merchant-token")) {
		t.Fatal("plaintext token in storage")
	}
	rr = call(http.MethodPost, "stores/new-gift/messages", "", "", `{"text":"Подарок коллеге до 2500 рублей"}`, 200)
	var proposal struct {
		Session string `json:"session_id"`
		Cart    *Cart  `json:"cart"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &proposal); err != nil || proposal.Cart == nil {
		t.Fatalf("missing cart: %s", rr.Body.String())
	}
	path := "stores/new-gift/carts/" + proposal.Cart.ID + "/confirm"
	rr = call(http.MethodPost, path, "", proposal.Session, `{"version":1}`, 200)
	var payment Checkout
	if err := json.Unmarshal(rr.Body.Bytes(), &payment); err != nil || payment.Status != "pending" {
		t.Fatalf("missing pending attempt: %s", rr.Body.String())
	}
	server, _ = open()
	rr = call(http.MethodGet, "stores/new-gift/checkouts/"+payment.ID, "", proposal.Session, "", 200)
	if !strings.Contains(rr.Body.String(), `"status":"paid"`) {
		t.Fatalf("stored attempt did not resume: %s", rr.Body.String())
	}
	call(http.MethodGet, "stores/other-shop/checkouts/"+payment.ID, "", proposal.Session, "", 404)
	orders := call(http.MethodGet, list+"/new-gift/orders", auth, "", "", 200)
	if !strings.Contains(orders.Body.String(), payment.ID) || strings.Contains(orders.Body.String(), proposal.Session) || strings.Contains(orders.Body.String(), "https://") {
		t.Fatalf("unexpected owner order summary: %s", orders.Body.String())
	}
	orders = call(http.MethodGet, list+"/other-shop/orders", auth, "", "", 200)
	if strings.Contains(orders.Body.String(), payment.ID) {
		t.Fatal("order disclosed to another store")
	}
	if err := p.saveSessions(ctx, map[string]*Session{}); err != sql.ErrNoRows {
		t.Fatalf("stale writer failed with %v, want sql.ErrNoRows", err)
	}
}
