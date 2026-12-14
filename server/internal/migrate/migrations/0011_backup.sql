-- Encrypted backup, for those who turn it on (ADR 0019). The key lets the server
-- run backups on its own; it only protects what is on the target, and the
-- server holds these files anyway.
CREATE TABLE backup_settings (
    user_id     TEXT    PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    target      TEXT    NOT NULL,
    repo        TEXT    NOT NULL,
    key         TEXT    NOT NULL,
    last_run_at INTEGER,
    last_ok_at  INTEGER,
    last_error  TEXT,
    last_files  INTEGER,
    last_sent   INTEGER,
    last_skipped INTEGER
);
