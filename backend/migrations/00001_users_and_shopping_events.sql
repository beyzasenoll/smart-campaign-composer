-- +goose Up
CREATE TABLE users (
    id            bigint  PRIMARY KEY,
    first_name    text    NOT NULL,
    last_name     text    NOT NULL,
    email         text,
    phone         text,
    city          text    NOT NULL,
    signup_date   date    NOT NULL,
    sms_consent   boolean NOT NULL,
    email_consent boolean NOT NULL
);

CREATE TABLE shopping_events (
    id          bigint        GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint        NOT NULL REFERENCES users (id),
    kind        text          NOT NULL CHECK (kind IN ('cart_add', 'purchase')),
    occurred_at timestamptz   NOT NULL,
    amount      numeric(10,2) NOT NULL CHECK (amount >= 0) -- in lira
);

-- Finds a person's latest cart addition or purchase.
CREATE INDEX ON shopping_events (user_id, kind, occurred_at);
