-- Usernames name each user's folder on disk (files/<username>/).
ALTER TABLE users ADD COLUMN username TEXT NOT NULL DEFAULT '';
UPDATE users SET username = lower(substr(email, 1, instr(email, '@') - 1)) || '-' || lower(substr(id, -6))
    WHERE username = '';
CREATE UNIQUE INDEX users_username ON users (username COLLATE NOCASE);

-- Browser and app sessions. Only a SHA-256 hash of the token is stored.
CREATE TABLE sessions (
    token_hash   TEXT    PRIMARY KEY,
    user_id      TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_agent   TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);

-- Name uniqueness by a Unicode case-folded key computed by the server
-- (COLLATE NOCASE only folds ASCII). See docs/adr/0003-file-names.md.
ALTER TABLE nodes ADD COLUMN name_key TEXT NOT NULL DEFAULT '';
UPDATE nodes SET name_key = lower(name);
DROP INDEX nodes_unique_name;
CREATE UNIQUE INDEX nodes_unique_name ON nodes (parent_id, name_key)
    WHERE parent_id IS NOT NULL AND trashed_at IS NULL;
CREATE INDEX nodes_list ON nodes (parent_id, kind, name_key) WHERE trashed_at IS NULL;

-- Where an upload is being written.
ALTER TABLE upload_sessions ADD COLUMN on_conflict TEXT NOT NULL DEFAULT 'rename'
    CHECK (on_conflict IN ('rename', 'replace', 'fail'));
