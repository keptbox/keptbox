-- Folders people work in together (ADR 0018). The folder stays in its owner's
-- tree; a row here lets another account act inside it.
CREATE TABLE shared_folders (
    node_id    TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (node_id, user_id)
);
CREATE INDEX shared_folders_user ON shared_folders (user_id);
