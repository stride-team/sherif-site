-- Quote requests submitted from the site. IP addresses are deliberately not stored.
CREATE TABLE IF NOT EXISTS requests (
    id         bigserial   PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    service    text        NOT NULL,
    params     jsonb       NOT NULL DEFAULT '{}',
    name       text        NOT NULL,
    phone      text        NOT NULL,
    comment    text        NOT NULL DEFAULT '',
    source     text        NOT NULL DEFAULT 'site',
    status     text        NOT NULL DEFAULT 'new'
);

CREATE INDEX IF NOT EXISTS requests_created_at_idx ON requests (created_at DESC);
