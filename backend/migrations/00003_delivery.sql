-- +goose Up
ALTER TABLE messages
    ADD key             uuid        NOT NULL DEFAULT gen_random_uuid(), -- the same for every attempt
    ADD status          text        NOT NULL DEFAULT 'waiting'
        CHECK (status IN ('waiting', 'sent', 'skipped', 'failed', 'unknown')),
    ADD attempts        integer     NOT NULL DEFAULT 0,
    ADD next_attempt_at timestamptz; -- empty until the campaign is started

-- Finds the next message: repeats first, then whichever has been due for the longest time.
CREATE INDEX ON messages (channel, (attempts = 0), next_attempt_at) WHERE status = 'waiting';

-- One row for each request to the provider, written before it is sent.
CREATE TABLE attempts (
    message_id  bigint      NOT NULL REFERENCES messages (id),
    number      integer     NOT NULL,
    worker      text        NOT NULL,
    started_at  timestamptz NOT NULL,
    finished_at timestamptz,
    result      text        CHECK (result IN ('accepted', 'rejected', 'throttled', 'error', 'unreachable', 'no_answer')),
    status_code integer, -- empty without an answer
    PRIMARY KEY (message_id, number)
);

-- Shared by all workers.
CREATE TABLE channels (
    name            text        PRIMARY KEY,
    next_request_at timestamptz NOT NULL DEFAULT '-infinity',
    paused_until    timestamptz NOT NULL DEFAULT '-infinity' -- after HTTP 429
);
INSERT INTO channels (name) VALUES ('sms'), ('email');

-- Belongs to the mock provider. Nothing else may use it.
CREATE TABLE provider_messages (
    key         text        PRIMARY KEY,
    id          uuid        NOT NULL DEFAULT gen_random_uuid(), -- what the provider calls the message
    channel     text        NOT NULL,
    content     bytea       NOT NULL, -- only a hash
    accepted_at timestamptz NOT NULL DEFAULT now(),
    repeats     integer     NOT NULL DEFAULT 0
);
