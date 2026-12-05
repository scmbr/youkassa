package shop

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Postgres stores merchant settings and catalogs. A versioned session snapshot
// stops an out-of-date checkout process before it can create a second payment.
type Postgres struct {
	db       *sql.DB
	secrets  cipher.AEAD
	revision int64
}

func OpenPostgres(ctx context.Context, db *sql.DB, encryptionKey string) (*Postgres, error) {
	p := &Postgres{db: db}
	if encryptionKey != "" {
		key, err := base64.StdEncoding.DecodeString(encryptionKey)
		if err != nil || len(key) != 32 {
			return nil, errors.New("PAYMENT_ENCRYPTION_KEY must be 32 bytes encoded as base64")
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		p.secrets, err = cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(6849950285)`); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	return p, tx.Commit()
}

//go:embed migrations/001_initial.sql
var schema string

func (p *Postgres) Seed(ctx context.Context, store Store, products []Product) error {
	return p.createStore(ctx, store, products, true)
}

func (p *Postgres) createStore(ctx context.Context, store Store, products []Product, seed bool) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO stores
		(id,name,logo_url,accent_color,greeting,description) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO NOTHING`, store.ID, store.Name, store.LogoURL, store.AccentColor, store.Greeting, store.Description)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 && !seed {
		return errStoreExists
	}
	if n == 1 {
		if err := insertProducts(ctx, tx, store.ID, products); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (p *Postgres) store(ctx context.Context, id string) (Store, error) {
	row := p.db.QueryRowContext(ctx, storeQuery+` WHERE s.id = $1`, id)
	return scanStore(row)
}

func (p *Postgres) stores(ctx context.Context) ([]Store, error) {
	rows, err := p.db.QueryContext(ctx, storeQuery+` ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stores := []Store{}
	for rows.Next() {
		store, err := scanStore(rows)
		if err != nil {
			return nil, err
		}
		stores = append(stores, store)
	}
	return stores, rows.Err()
}

const storeQuery = `SELECT s.id,s.name,s.logo_url,s.accent_color,s.greeting,s.description,
	EXISTS (SELECT 1 FROM payment_connections p WHERE p.store_id=s.id) FROM stores s`

func scanStore(row interface{ Scan(...any) error }) (Store, error) {
	var store Store
	err := row.Scan(&store.ID, &store.Name, &store.LogoURL, &store.AccentColor, &store.Greeting, &store.Description, &store.PaymentConnected)
	if errors.Is(err, sql.ErrNoRows) {
		err = errStoreMissing
	}
	return store, err
}

func (p *Postgres) products(ctx context.Context, store string) ([]Product, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT sku,title,price_minor,stock FROM products WHERE store_id=$1 ORDER BY position,sku`, store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := []Product{}
	for rows.Next() {
		var item Product
		if err := rows.Scan(&item.SKU, &item.Title, &item.Price, &item.Stock); err != nil {
			return nil, err
		}
		products = append(products, item)
	}
	return products, rows.Err()
}

func (p *Postgres) replaceCatalog(ctx context.Context, store string, products []Product) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM stores WHERE id=$1 FOR UPDATE`, store).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errStoreMissing
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM products WHERE store_id=$1`, store); err != nil {
		return err
	}
	if err := insertProducts(ctx, tx, store, products); err != nil {
		return err
	}
	return tx.Commit()
}

func insertProducts(ctx context.Context, tx *sql.Tx, store string, products []Product) error {
	for position, item := range products {
		if _, err := tx.ExecContext(ctx, `INSERT INTO products
			(store_id,sku,title,price_minor,stock,position) VALUES ($1,$2,$3,$4,$5,$6)`,
			store, item.SKU, item.Title, item.Price, item.Stock, position); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) connect(ctx context.Context, store, token string) error {
	if p.secrets == nil {
		return errors.New("payment encryption key is unavailable")
	}
	nonce := make([]byte, p.secrets.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := p.secrets.Seal(nonce, nonce, []byte(token), []byte(store))
	result, err := p.db.ExecContext(ctx, `INSERT INTO payment_connections
		(store_id,sealed_token) VALUES ($1,$2) ON CONFLICT (store_id) DO NOTHING`, store, sealed)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errConnectionExists
	}
	return err
}

func (p *Postgres) paymentToken(ctx context.Context, store string) (string, error) {
	var sealed []byte
	err := p.db.QueryRowContext(ctx, `SELECT sealed_token FROM payment_connections WHERE store_id=$1`, store).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if p.secrets == nil || len(sealed) < p.secrets.NonceSize() {
		return "", errors.New("payment encryption key is unavailable or connection data is malformed")
	}
	n := p.secrets.NonceSize()
	token, err := p.secrets.Open(nil, sealed[:n], sealed[n:], []byte(store))
	return string(token), err
}

func (p *Postgres) loadSessions(ctx context.Context, existing map[string]*Session) (map[string]*Session, error) {
	if existing == nil {
		existing = map[string]*Session{}
	}
	snapshot, err := json.Marshal(existing)
	if err != nil {
		return nil, err
	}
	if _, err := p.db.ExecContext(ctx, `INSERT INTO checkout_state (singleton,sessions) VALUES (true,$1::jsonb)
		ON CONFLICT (singleton) DO NOTHING`, string(snapshot)); err != nil {
		return nil, err
	}
	if err := p.db.QueryRowContext(ctx, `SELECT revision,sessions FROM checkout_state WHERE singleton`).Scan(&p.revision, &snapshot); err != nil {
		return nil, err
	}
	sessions := map[string]*Session{}
	err = json.Unmarshal(snapshot, &sessions)
	return sessions, err
}

func (p *Postgres) saveSessions(ctx context.Context, sessions map[string]*Session) error {
	snapshot, err := json.Marshal(sessions)
	if err != nil {
		return err
	}
	return p.db.QueryRowContext(ctx, `UPDATE checkout_state SET sessions=$1::jsonb,
		revision=revision+1 WHERE singleton AND revision=$2 RETURNING revision`, string(snapshot), p.revision).Scan(&p.revision)
}

func validToken(token string) bool {
	return token != "" && len(token) <= 8192 && !strings.ContainsAny(token, " \t\r\n")
}
