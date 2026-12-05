package shop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Selection struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}
type Product struct {
	SKU   string `json:"sku"`
	Title string `json:"title"`
	Price int64  `json:"unit_price_minor"`
	Stock int64  `json:"stock"`
}
type Item struct {
	SKU      string `json:"sku"`
	Title    string `json:"title"`
	Quantity int64  `json:"quantity"`
	Price    int64  `json:"unit_price_minor"`
}
type Cart struct {
	ID       string `json:"cart_id"`
	Version  int    `json:"version"`
	Currency string `json:"currency"`
	Total    int64  `json:"total_minor"`
	Items    []Item `json:"items"`
}
type Checkout struct {
	ID       string  `json:"checkout_id"`
	Status   string  `json:"status"`
	URL      *string `json:"checkout_url"`
	Amount   int64   `json:"amount_minor"`
	Currency string  `json:"currency"`
}
type Attempt struct {
	CreatedAt time.Time
	Checkout  Checkout
	CartID    string
	Version   int
	PaymentID string
	Rejected  bool
}
type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Session struct {
	ID       string
	Store    string
	Expires  time.Time
	Budget   int64
	Cart     *Cart
	Attempts map[string]*Attempt
	History  []Turn
}
type Payment struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Amount struct {
		Value    string `json:"value"`
		Currency string `json:"currency"`
	} `json:"amount"`
	URL string `json:"confirmation_url"`
}
type Provider interface {
	Ready(context.Context) error
	Create(context.Context, int64, string) (Payment, error)
	Get(context.Context, string) (Payment, error)
}
type Proposal struct {
	Kind   string      `json:"kind"`
	Reply  string      `json:"reply"`
	Budget int64       `json:"budget_minor"`
	Items  []Selection `json:"items"`
}
type Advisor interface {
	Select(context.Context, []Product, []Turn, int64) (Proposal, error)
}

var ErrUnavailable = errors.New("provider unavailable or request definitely rejected")

type Server struct {
	mu                sync.Mutex
	sessions          map[string]*Session
	catalog           func() (map[string][]Product, error)
	providers         map[string]Provider
	advisor           Advisor
	statePath         string
	poisoned          bool
	database          *Postgres
	adminToken        string
	mcpURL            string
	staticConnections map[string]bool
}

func New(path string, catalog func() (map[string][]Product, error), providers map[string]Provider, advisor Advisor) (*Server, error) {
	s := &Server{sessions: map[string]*Session{}, catalog: catalog, providers: providers, advisor: advisor, statePath: path}
	if path != "" {
		b, e := os.ReadFile(path)
		if e == nil {
			if e = json.Unmarshal(b, &s.sessions); e != nil {
				return nil, e
			}
		} else if !os.IsNotExist(e) {
			return nil, e
		}
	}
	s.recoverCreating()
	return s, nil
}

func (s *Server) recoverCreating() {
	for _, session := range s.sessions {
		for _, a := range session.Attempts {
			if a.Checkout.Status == "creating" {
				a.Checkout.Status = "unknown"
			}
		}
	}
}
func id(prefix string) string {
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return prefix + hex.EncodeToString(b)
}
func (s *Server) save() error {
	if s.poisoned {
		return errors.New("state persistence failed; restart required")
	}
	if s.database != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := s.database.saveSessions(ctx, s.sessions)
		if err != nil {
			s.poisoned = true
		}
		return err
	}
	if s.statePath == "" {
		return nil
	}
	b, e := json.Marshal(s.sessions)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(s.statePath), 0700); e == nil {
		var f *os.File
		f, e = os.CreateTemp(filepath.Dir(s.statePath), "state-*")
		if e == nil {
			name := f.Name()
			defer os.Remove(name)
			if e = f.Chmod(0600); e == nil {
				_, e = f.Write(b)
			}
			if e == nil {
				e = f.Sync()
			}
			ce := f.Close()
			if e == nil {
				e = ce
			}
			if e == nil {
				e = os.Rename(name, s.statePath)
			}
		}
	}
	if e != nil {
		s.poisoned = true
	}
	return e
}
func LoadCatalog(path string) func() (map[string][]Product, error) {
	return func() (map[string][]Product, error) {
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		var c map[string][]Product
		e = json.Unmarshal(b, &c)
		if e != nil {
			return nil, e
		}
		for _, ps := range c {
			seen := map[string]bool{}
			for _, p := range ps {
				if p.SKU == "" || seen[p.SKU] || p.Price <= 0 || p.Price > 100000000 || p.Stock < 0 {
					return nil, errors.New("invalid catalog")
				}
				seen[p.SKU] = true
			}
		}
		return c, nil
	}
}
func price(products []Product, selections []Selection) (Cart, error) {
	c := Cart{Currency: "RUB", Items: []Item{}}
	seen := map[string]bool{}
	if len(selections) > 100 {
		return c, errors.New("too many items")
	}
	for _, sel := range selections {
		if sel.Quantity < 1 || sel.Quantity > 100 || seen[sel.SKU] {
			return c, errors.New("invalid quantity or duplicate SKU")
		}
		seen[sel.SKU] = true
		found := false
		for _, p := range products {
			if p.SKU == sel.SKU && p.Stock >= sel.Quantity {
				c.Items = append(c.Items, Item{p.SKU, p.Title, sel.Quantity, p.Price})
				c.Total += sel.Quantity * p.Price
				found = true
				break
			}
		}
		if !found {
			return c, errors.New("unavailable SKU")
		}
	}
	return c, nil
}
func selections(c *Cart) []Selection {
	out := []Selection{}
	for _, i := range c.Items {
		out = append(out, Selection{i.SKU, i.Quantity})
	}
	return out
}
func equal(a, b Cart) bool {
	if a.Total != b.Total || len(a.Items) != len(b.Items) {
		return false
	}
	for i := range a.Items {
		if a.Items[i] != b.Items[i] {
			return false
		}
	}
	return true
}
