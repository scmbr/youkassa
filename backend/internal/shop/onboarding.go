package shop

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Store struct {
	ID               string `json:"store_id"`
	Name             string `json:"name"`
	LogoURL          string `json:"logo_url"`
	AccentColor      string `json:"accent_color"`
	Greeting         string `json:"greeting"`
	Description      string `json:"description"`
	PaymentConnected bool   `json:"payment_connected,omitempty"`
}

var (
	errStoreExists      = errors.New("store already exists")
	errStoreMissing     = errors.New("store not found")
	errConnectionExists = errors.New("payment connection already exists")
	storeIDPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	accentPattern       = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func DemoStores() []Store {
	return []Store{
		{ID: "gifts-demo", Name: "Тёплый повод", LogoURL: "/gift.svg", AccentColor: "#0055FF", Greeting: "Кому подбираем подарок? Расскажите о человеке и бюджете.", Description: "Небольшие подарки. Большое внимание."},
		{ID: "craft-demo", Name: "Тихая мастерская", LogoURL: "/craft.svg", AccentColor: "#303B65", Greeting: "Что хотите создать? Расскажите об увлечении и бюджете.", Description: "Всё для времени, проведённого своими руками."},
	}
}

// EnableOnboarding loads merchant configuration before the server starts.
func (s *Server) EnableOnboarding(ctx context.Context, db *Postgres, adminToken, mcpURL string, staticConnections map[string]bool) error {
	s.database = db
	s.adminToken = adminToken
	s.mcpURL = mcpURL
	s.staticConnections = staticConnections
	if db == nil {
		return nil
	}
	sessions, err := db.loadSessions(ctx, s.sessions)
	if err != nil {
		return err
	}
	s.sessions = sessions
	s.recoverCreating()
	return nil
}

func (s *Server) loadProducts(ctx context.Context, store string) ([]Product, error) {
	if s.database != nil {
		if _, err := s.database.store(ctx, store); err != nil {
			return nil, err
		}
		return s.database.products(ctx, store)
	}
	catalogs, err := s.catalog()
	if err != nil {
		return nil, err
	}
	if products, ok := catalogs[store]; ok {
		return products, nil
	}
	return nil, errStoreMissing
}

func (s *Server) paymentProvider(ctx context.Context, store string) (Provider, error) {
	if p := s.providers[store]; p != nil {
		return p, nil
	}
	if s.database == nil {
		return nil, nil
	}
	token, err := s.database.paymentToken(ctx, store)
	if err != nil || token == "" {
		return nil, err
	}
	return &MCP{URL: s.mcpURL, Token: token}, nil
}

func (s *Server) publicConfig(w http.ResponseWriter, r *http.Request, id string) {
	var store Store
	if s.database != nil {
		config, err := s.database.store(r.Context(), id)
		if err != nil {
			merchantError(w, err)
			return
		}
		store = config
	} else {
		i := slices.IndexFunc(DemoStores(), func(s Store) bool { return s.ID == id })
		if i == -1 {
			merchantError(w, errStoreMissing)
			return
		}
		store = DemoStores()[i]
	}
	store.PaymentConnected = false
	products, err := s.loadProducts(r.Context(), id)
	if err != nil {
		merchantError(w, err)
		return
	}
	if products == nil {
		products = []Product{}
	}
	respond(w, http.StatusOK, struct {
		Store
		Products []Product `json:"products"`
	}{store, products})
}

func (s *Server) owner(w http.ResponseWriter, r *http.Request, parts []string) {
	w.Header().Set("Cache-Control", "no-store")
	if s.adminToken == "" || s.database == nil {
		failure(w, http.StatusServiceUnavailable, "unavailable", "Настройка магазинов недоступна.")
		return
	}
	expected := sha256.Sum256([]byte("Bearer " + s.adminToken))
	actual := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	if subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 {
		failure(w, http.StatusUnauthorized, "unauthorized", "Требуется доступ владельца.")
		return
	}
	switch {
	case len(parts) == 4 && r.Method == http.MethodGet:
		stores, err := s.database.stores(r.Context())
		if err != nil {
			merchantError(w, err)
			return
		}
		for i := range stores {
			stores[i].PaymentConnected = stores[i].PaymentConnected || s.staticConnections[stores[i].ID]
		}
		respond(w, http.StatusOK, map[string][]Store{"stores": stores})
	case len(parts) == 4 && r.Method == http.MethodPost:
		var store Store
		if !decode(w, r, &store) {
			return
		}
		store.Name = strings.TrimSpace(store.Name)
		if store.AccentColor == "" {
			store.AccentColor = "#0055FF"
		}
		if !validStore(store) {
			failure(w, 400, "invalid_request", "Проверьте ID, название, параметры темы и адрес логотипа.")
			return
		}
		store.PaymentConnected = false
		if err := s.database.createStore(r.Context(), store, nil, false); err != nil {
			merchantError(w, err)
			return
		}
		respond(w, http.StatusCreated, store)
	case len(parts) == 6 && parts[5] == "orders" && r.Method == http.MethodGet:
		s.ownerOrders(w, r, parts[4])
	case len(parts) == 6 && parts[5] == "catalog" && r.Method == http.MethodPut:
		s.ownerCatalog(w, r, parts[4])
	case len(parts) == 6 && parts[5] == "payment-connection" && r.Method == http.MethodPut:
		s.ownerConnection(w, r, parts[4])
	default:
		failure(w, 404, "not_found", "Не найдено.")
	}
}

func validStore(store Store) bool {
	if !storeIDPattern.MatchString(store.ID) || store.Name == "" || len(store.Name) > 160 ||
		!accentPattern.MatchString(store.AccentColor) || len(store.Greeting) > 1000 ||
		len(store.Description) > 1000 || len(store.LogoURL) > 1000 {
		return false
	}
	if store.LogoURL == "" {
		return true
	}
	if strings.ContainsAny(store.LogoURL, "\\\"'<> \t\r\n") || strings.HasPrefix(store.LogoURL, "//") {
		return false
	}
	u, err := url.Parse(store.LogoURL)
	return err == nil && (u.Scheme == "" && u.Host == "" && strings.HasPrefix(u.Path, "/") ||
		u.Scheme == "https" && u.Hostname() != "" && u.User == nil)
}

func (s *Server) ownerCatalog(w http.ResponseWriter, r *http.Request, store string) {
	var request struct {
		Products []Product `json:"products"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(&struct{}{}) != io.EOF || !validProducts(request.Products) {
		failure(w, 400, "invalid_request", "Каталог должен содержать до 10 000 товаров с уникальными артикулами, ценой в копейках и остатком.")
		return
	}
	if err := s.database.replaceCatalog(r.Context(), store, request.Products); err != nil {
		merchantError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validProducts(products []Product) bool {
	if products == nil || len(products) > 10000 {
		return false
	}
	seen := map[string]bool{}
	for _, product := range products {
		if strings.TrimSpace(product.SKU) != product.SKU || product.SKU == "" || len(product.SKU) > 120 ||
			strings.TrimSpace(product.Title) == "" || len(product.Title) > 400 ||
			product.Price <= 0 || product.Price > 100000000 || product.Stock < 0 || seen[product.SKU] {
			return false
		}
		seen[product.SKU] = true
	}
	return true
}

func (s *Server) ownerConnection(w http.ResponseWriter, r *http.Request, id string) {
	var request struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &request) {
		return
	}
	if !validToken(request.Token) {
		failure(w, 400, "invalid_request", "Проверьте токен MCP.")
		return
	}
	store, err := s.database.store(r.Context(), id)
	if err != nil {
		merchantError(w, err)
		return
	}
	if store.PaymentConnected || s.staticConnections[id] {
		merchantError(w, errConnectionExists)
		return
	}
	if s.database.secrets == nil {
		failure(w, 503, "unavailable", "На сервере не настроен ключ хранения токенов.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	client := &MCP{URL: s.mcpURL, Token: request.Token}
	if err := client.Ready(ctx); err != nil {
		failure(w, 422, "connection_unavailable", "ЮKassa не подтвердила доступ к инструментам MCP.")
		return
	}
	if err := s.database.connect(ctx, id, request.Token); err != nil {
		merchantError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func merchantError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errStoreMissing):
		failure(w, 404, "not_found", "Магазин не найден.")
	case errors.Is(err, errConnectionExists):
		failure(w, 409, "connection_exists", "Платёжное подключение уже настроено.")
	case errors.Is(err, errStoreExists):
		failure(w, 409, "store_exists", "Магазин с таким ID уже существует.")
	default:
		failure(w, 503, "unavailable", "Данные магазина недоступны.")
	}
}

type ownerOrder struct {
	ID        string     `json:"checkout_id"`
	Status    string     `json:"status"`
	Amount    int64      `json:"amount_minor"`
	Currency  string     `json:"currency"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

func (s *Server) ownerOrders(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := s.database.store(r.Context(), id); err != nil {
		merchantError(w, err)
		return
	}
	orders := []ownerOrder{}
	s.mu.Lock()
	if s.poisoned {
		s.mu.Unlock()
		failure(w, 503, "unavailable", "Журнал заказов недоступен.")
		return
	}
	for _, session := range s.sessions {
		if session.Store != id {
			continue
		}
		for _, attempt := range session.Attempts {
			order := ownerOrder{ID: attempt.Checkout.ID, Status: attempt.Checkout.Status,
				Amount: attempt.Checkout.Amount, Currency: attempt.Checkout.Currency}
			if !attempt.CreatedAt.IsZero() {
				stamp := attempt.CreatedAt
				order.CreatedAt = &stamp
			}
			orders = append(orders, order)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(orders, func(a, b ownerOrder) int {
		if a.CreatedAt != nil && b.CreatedAt != nil {
			if result := b.CreatedAt.Compare(*a.CreatedAt); result != 0 {
				return result
			}
		} else if a.CreatedAt != nil {
			return -1
		} else if b.CreatedAt != nil {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(orders) > 100 {
		orders = orders[:100]
	}
	respond(w, 200, map[string][]ownerOrder{"orders": orders})
}
