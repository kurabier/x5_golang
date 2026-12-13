-- +goose Up

CREATE TABLE orders (
    id          UUID        PRIMARY KEY,
    status      TEXT        NOT NULL,
    total_price BIGINT      NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT orders_status_check
        CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    CONSTRAINT orders_total_price_check
        CHECK (total_price > 0)
);

CREATE INDEX orders_created_at_idx ON orders (created_at, id);

CREATE TABLE order_items (
    order_id UUID   NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position INT    NOT NULL,
    name     TEXT   NOT NULL,
    quantity BIGINT NOT NULL,
    price    BIGINT NOT NULL,

    PRIMARY KEY (order_id, position),

    CONSTRAINT order_items_position_check CHECK (position >= 0),
    CONSTRAINT order_items_name_check     CHECK (btrim(name) <> ''),
    CONSTRAINT order_items_quantity_check CHECK (quantity > 0),
    CONSTRAINT order_items_price_check    CHECK (price > 0)
);

CREATE TABLE order_status_history (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id   UUID        NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    status     TEXT        NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL,

    CONSTRAINT order_status_history_status_check
        CHECK (status IN ('new', 'processing', 'completed', 'cancelled'))
);

CREATE INDEX order_status_history_order_idx
    ON order_status_history (order_id, changed_at, id);

-- +goose Down
DROP TABLE IF EXISTS order_status_history;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
