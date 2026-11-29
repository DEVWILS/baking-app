-- +goose Up

-- Every amount of money in this schema is an integer in the currency's
-- smallest unit (kobo for NGN). Nothing is ever stored as a float.

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
    password_hash TEXT NOT NULL,
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    role          TEXT NOT NULL DEFAULT 'customer' CHECK (role IN ('customer', 'admin')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Email is unique regardless of case.
CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email));

CREATE TABLE sessions (
    -- SHA-256 of the cookie token; the token itself is never stored.
    token_hash BYTEA PRIMARY KEY CHECK (length(token_hash) = 32),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE products (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(slug) <= 80),
    name           TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description    TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 1000),
    category       TEXT NOT NULL CHECK (length(category) BETWEEN 1 AND 60),
    price_minor    BIGINT NOT NULL CHECK (price_minor >= 0),
    accent         TEXT NOT NULL DEFAULT 'wheat'
                   CHECK (accent IN ('sunrise', 'wheat', 'lemon', 'cocoa', 'herb', 'berry')),
    -- The default batch size used when a new bake day is opened for sale.
    daily_capacity INT NOT NULL DEFAULT 12 CHECK (daily_capacity BETWEEN 0 AND 10000),
    active         BOOLEAN NOT NULL DEFAULT true,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per product per bake day. reserved counts units held by pending
-- and paid orders; it can never exceed capacity or drop below zero.
CREATE TABLE inventory (
    product_id BIGINT NOT NULL REFERENCES products (id),
    bake_date  DATE NOT NULL,
    capacity   INT NOT NULL CHECK (capacity BETWEEN 0 AND 10000),
    reserved   INT NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    PRIMARY KEY (product_id, bake_date),
    CONSTRAINT inventory_reserved_within_capacity CHECK (reserved <= capacity)
);

CREATE INDEX inventory_bake_date_idx ON inventory (bake_date);

CREATE TABLE orders (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users (id),
    status              TEXT NOT NULL DEFAULT 'pending_payment'
                        CHECK (status IN ('pending_payment', 'paid', 'preparing', 'ready', 'picked_up', 'expired')),
    pickup_date         DATE NOT NULL,
    total_minor         BIGINT NOT NULL CHECK (total_minor >= 0),
    currency            TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    provider            TEXT NOT NULL,
    provider_reference  TEXT NOT NULL UNIQUE,
    payment_access_code TEXT,
    payment_url         TEXT,
    expires_at          TIMESTAMPTZ NOT NULL,
    paid_at             TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- An order that has moved past payment must record when it was paid.
    CONSTRAINT orders_paid_at_required
        CHECK (status IN ('pending_payment', 'expired') OR paid_at IS NOT NULL)
);

CREATE INDEX orders_user_created_idx ON orders (user_id, created_at DESC);
CREATE INDEX orders_pickup_date_idx ON orders (pickup_date, status);
CREATE INDEX orders_pending_expiry_idx ON orders (expires_at) WHERE status = 'pending_payment';

CREATE TABLE order_items (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id         UUID NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id       BIGINT NOT NULL REFERENCES products (id),
    -- Name and price are copied at purchase so old orders never change.
    product_name     TEXT NOT NULL,
    unit_price_minor BIGINT NOT NULL CHECK (unit_price_minor >= 0),
    quantity         INT NOT NULL CHECK (quantity > 0),
    UNIQUE (order_id, product_id)
);

-- Every webhook event is recorded once under its natural key, which is what
-- makes webhook handling idempotent.
CREATE TABLE payment_events (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider          TEXT NOT NULL,
    reference         TEXT NOT NULL,
    event_type        TEXT NOT NULL,
    provider_event_id TEXT,
    order_id          UUID REFERENCES orders (id),
    payload           JSONB NOT NULL,
    outcome           TEXT,
    received_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at      TIMESTAMPTZ,
    UNIQUE (provider, reference, event_type)
);

CREATE INDEX payment_events_outcome_idx ON payment_events (outcome) WHERE outcome = 'refund_required';

-- +goose Down
DROP TABLE payment_events;
DROP TABLE order_items;
DROP TABLE orders;
DROP TABLE inventory;
DROP TABLE products;
DROP TABLE sessions;
DROP TABLE users;
