CREATE TABLE processed_releases (
    release_id  TEXT        PRIMARY KEY,
    product_id  BIGINT      NOT NULL,
    quantity    INTEGER     NOT NULL,
    released_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
