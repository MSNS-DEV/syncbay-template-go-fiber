CREATE TABLE links (
    id              BIGSERIAL PRIMARY KEY,
    code            TEXT        NOT NULL CHECK (char_length(code) BETWEEN 3 AND 32),
    target_url      TEXT        NOT NULL CHECK (char_length(target_url) <= 2048),
    edit_token_hash BYTEA       NOT NULL CHECK (octet_length(edit_token_hash) = 32),
    disabled        BOOLEAN     NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX links_code_lower_key ON links (lower(code));

CREATE TABLE clicks (
    id            BIGSERIAL PRIMARY KEY,
    link_id       BIGINT      NOT NULL REFERENCES links (id) ON DELETE CASCADE,
    clicked_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    referrer_host TEXT        NOT NULL,
    ua_family     TEXT        NOT NULL,
    country       TEXT        CHECK (country IS NULL OR char_length(country) = 2)
);

CREATE INDEX clicks_link_time_idx ON clicks (link_id, clicked_at);
