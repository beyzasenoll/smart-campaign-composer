-- +goose Up
CREATE TABLE campaigns (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brief       text        NOT NULL,
    audience    jsonb       NOT NULL, -- the checked answer of the model
    audience_at timestamptz NOT NULL, -- "the last 30 days" end here
    sms         text        NOT NULL,
    subject     text        NOT NULL,
    body        text        NOT NULL,
    version     integer     NOT NULL DEFAULT 1,
    recipients  bytea       NOT NULL, -- a hash of who gets which channel, as the marketer saw it
    approved_at timestamptz,
    started_at  timestamptz CHECK (started_at IS NULL OR approved_at IS NOT NULL)
);

-- One message for each person and channel, created by the approval.
CREATE TABLE messages (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id bigint NOT NULL REFERENCES campaigns (id),
    user_id     bigint NOT NULL REFERENCES users (id),
    channel     text   NOT NULL CHECK (channel IN ('sms', 'email')),
    address     text   NOT NULL,
    subject     text   CHECK ((subject IS NOT NULL) = (channel = 'email')),
    body        text   NOT NULL,
    UNIQUE (campaign_id, user_id, channel)
);
