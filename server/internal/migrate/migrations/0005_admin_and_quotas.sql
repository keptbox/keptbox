-- Disabled accounts cannot sign in; their sessions and share links stop
-- working. Files are kept.
ALTER TABLE users ADD COLUMN disabled_at INTEGER;

-- Upload links can be capped, so that a link cannot be used to fill the disk.
ALTER TABLE share_links ADD COLUMN max_upload_bytes INTEGER;
ALTER TABLE share_links ADD COLUMN uploaded_bytes INTEGER NOT NULL DEFAULT 0;

-- Storage used per user (files, including the trash).
CREATE INDEX nodes_owner_usage ON nodes (owner_id, size) WHERE kind = 'file';
