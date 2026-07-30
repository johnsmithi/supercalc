CREATE TABLE sessions (
    id           UUID PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_agent   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE calculations (
    id         UUID PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    expression TEXT NOT NULL,
    -- double precision, not numeric: this is a calculator, not money. Anything
    -- financial would be int64 minor units instead.
    result     DOUBLE PRECISION NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Matches the only list query: history for one session, newest first.
CREATE INDEX calculations_session_created_idx
    ON calculations (session_id, created_at DESC);
