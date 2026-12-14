-- Kept so owners can copy a link again later, like in other drives. Lookups
-- still go through token_hash. (Whoever can read this database can usually
-- read the files themselves; database backups are encrypted.)
ALTER TABLE share_links ADD COLUMN token TEXT;

-- Uploads made through an upload link belong to that link: only the same
-- link can resume or cancel them.
ALTER TABLE upload_sessions ADD COLUMN link_id TEXT REFERENCES share_links (id) ON DELETE CASCADE;

-- Server-wide values, e.g. the key that signs "password entered" cookies.
CREATE TABLE server_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
