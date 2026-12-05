CREATE TABLE IF NOT EXISTS stores (
    id text PRIMARY KEY,
    name text NOT NULL,
    logo_url text NOT NULL,
    accent_color text NOT NULL,
    greeting text NOT NULL,
    description text NOT NULL
);
CREATE TABLE IF NOT EXISTS products (
    store_id text NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    sku text NOT NULL,
    title text NOT NULL,
    price_minor bigint NOT NULL CHECK (price_minor BETWEEN 1 AND 100000000),
    stock bigint NOT NULL CHECK (stock >= 0),
    position integer NOT NULL CHECK (position >= 0),
    PRIMARY KEY (store_id, sku)
);
CREATE TABLE IF NOT EXISTS payment_connections (
    store_id text PRIMARY KEY REFERENCES stores(id) ON DELETE CASCADE,
    sealed_token bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS checkout_state (
    singleton boolean PRIMARY KEY CHECK (singleton),
    revision bigint NOT NULL DEFAULT 0,
    sessions jsonb NOT NULL
);
