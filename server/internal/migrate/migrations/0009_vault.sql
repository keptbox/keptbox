-- The vault (ADR 0017). The server stores these values but cannot read them:
-- header holds the wrapped vault key, meta an encrypted name. The files
-- themselves are ordinary nodes holding ciphertext.
CREATE TABLE vault (
    user_id         TEXT    PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    header          TEXT    NOT NULL,
    previous_header TEXT,
    revision        INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

CREATE TABLE vault_items (
    node_id    TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    meta       TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);
