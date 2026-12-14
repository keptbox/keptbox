-- KeptCloud initial schema.
-- IDs are ULIDs stored as TEXT. Timestamps are Unix milliseconds (INTEGER).
-- See docs/adr/0002-sync-protocol.md for how nodes, revisions and the change
-- log work together.

CREATE TABLE users (
    id            TEXT    PRIMARY KEY,
    email         TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    display_name  TEXT    NOT NULL,
    password_hash TEXT,                       -- NULL for OIDC/passkey-only accounts
    is_admin      INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    quota_bytes   INTEGER,                    -- NULL = unlimited
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

-- A device is one installation of a client (desktop, phone, browser).
CREATE TABLE devices (
    id           TEXT    PRIMARY KEY,
    user_id      TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    platform     TEXT    NOT NULL,            -- web, windows, macos, linux, android, ios
    last_seen_at INTEGER,
    created_at   INTEGER NOT NULL
);
CREATE INDEX devices_user ON devices (user_id);

-- The file tree. Every user has exactly one root directory (parent_id NULL).
-- id never changes, so renames and moves are not mistaken for delete + create.
CREATE TABLE nodes (
    id           TEXT    PRIMARY KEY,
    owner_id     TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    parent_id    TEXT    REFERENCES nodes (id),
    name         TEXT    NOT NULL,            -- NFC-normalized by the API
    kind         TEXT    NOT NULL CHECK (kind IN ('file', 'dir')),
    size         INTEGER NOT NULL DEFAULT 0,
    content_hash TEXT,                        -- BLAKE3 hex; NULL for directories
    mime         TEXT,
    rev          INTEGER NOT NULL DEFAULT 1,  -- bumped on every change to this node
    mtime        INTEGER NOT NULL,
    created_at   INTEGER NOT NULL,
    trashed_at   INTEGER,
    CHECK ((parent_id IS NULL) = (name = '')),
    CHECK (kind = 'file' OR content_hash IS NULL)
);
CREATE UNIQUE INDEX nodes_one_root ON nodes (owner_id) WHERE parent_id IS NULL;
-- Names are unique per folder, case-insensitively, so that Windows and macOS
-- clients never see two entries that collide on their file systems.
CREATE UNIQUE INDEX nodes_unique_name ON nodes (parent_id, name COLLATE NOCASE)
    WHERE parent_id IS NOT NULL AND trashed_at IS NULL;
CREATE INDEX nodes_parent ON nodes (parent_id);
CREATE INDEX nodes_trashed ON nodes (owner_id, trashed_at) WHERE trashed_at IS NOT NULL;

-- Previous contents of files. The current content is the file on disk.
CREATE TABLE node_versions (
    id           TEXT    PRIMARY KEY,
    node_id      TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    rev          INTEGER NOT NULL,
    size         INTEGER NOT NULL,
    content_hash TEXT    NOT NULL,
    device_id    TEXT    REFERENCES devices (id) ON DELETE SET NULL,
    created_at   INTEGER NOT NULL,
    UNIQUE (node_id, rev)
);

-- Append-only journal of every change, per owner. Clients keep a cursor (the
-- last seq they saw) and fetch only what changed since.
CREATE TABLE change_log (
    seq       INTEGER PRIMARY KEY AUTOINCREMENT,
    owner_id  TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    node_id   TEXT    NOT NULL,              -- no FK: entries outlive purged nodes
    op        TEXT    NOT NULL CHECK (op IN ('create', 'update', 'move', 'trash', 'restore', 'purge')),
    rev       INTEGER NOT NULL,
    device_id TEXT,
    at        INTEGER NOT NULL
);
CREATE INDEX change_log_owner_seq ON change_log (owner_id, seq);

-- Sharing with other users of the same server.
CREATE TABLE shares (
    id         TEXT    PRIMARY KEY,
    node_id    TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    grantee_id TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       TEXT    NOT NULL CHECK (role IN ('viewer', 'editor')),
    created_by TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    UNIQUE (node_id, grantee_id)
);
CREATE INDEX shares_grantee ON shares (grantee_id);

-- Public links. Only a hash of the token is stored.
CREATE TABLE share_links (
    id             TEXT    PRIMARY KEY,
    node_id        TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    token_hash     TEXT    NOT NULL UNIQUE,
    password_hash  TEXT,
    allow_download INTEGER NOT NULL DEFAULT 1 CHECK (allow_download IN (0, 1)),
    allow_upload   INTEGER NOT NULL DEFAULT 0 CHECK (allow_upload IN (0, 1)),
    expires_at     INTEGER,
    max_downloads  INTEGER,
    download_count INTEGER NOT NULL DEFAULT 0,
    created_by     TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at     INTEGER NOT NULL,
    revoked_at     INTEGER
);
CREATE INDEX share_links_node ON share_links (node_id);

-- Resumable uploads in progress (tus).
CREATE TABLE upload_sessions (
    id         TEXT    PRIMARY KEY,
    user_id    TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    parent_id  TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    size       INTEGER NOT NULL,
    received   INTEGER NOT NULL DEFAULT 0,
    base_rev   INTEGER,                      -- set when overwriting an existing file
    device_id  TEXT    REFERENCES devices (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX upload_sessions_expiry ON upload_sessions (expires_at);

-- Durable background job queue (previews, transcodes, indexing). No Redis.
CREATE TABLE jobs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT    NOT NULL,
    payload    TEXT    NOT NULL DEFAULT '{}', -- JSON
    status     TEXT    NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    run_after  INTEGER NOT NULL,
    last_error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX jobs_ready ON jobs (status, run_after);

-- Per-app passwords for WebDAV and other clients that cannot do OIDC/passkeys.
CREATE TABLE app_passwords (
    id           TEXT    PRIMARY KEY,
    user_id      TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    hash         TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);
CREATE INDEX app_passwords_user ON app_passwords (user_id);
