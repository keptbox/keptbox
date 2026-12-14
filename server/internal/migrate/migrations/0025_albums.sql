-- Albums (ADR 0034). An album shows photos and videos where they are: it holds
-- references to nodes, never files, and taking a photo out of an album leaves the
-- file alone. Members may look, and those allowed may add their own photos.
CREATE TABLE albums (
    id         TEXT    PRIMARY KEY,
    owner_id   TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    cover_id   TEXT    REFERENCES nodes (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX albums_owner ON albums (owner_id);

CREATE TABLE album_members (
    album_id   TEXT    NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    can_add    INTEGER NOT NULL DEFAULT 1 CHECK (can_add IN (0, 1)),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (album_id, user_id)
);
CREATE INDEX album_members_user ON album_members (user_id);

-- added_by is always the node's owner: only one's own photos go in.
CREATE TABLE album_items (
    album_id TEXT    NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    node_id  TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    added_by TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at INTEGER NOT NULL,
    PRIMARY KEY (album_id, node_id)
);
CREATE INDEX album_items_node ON album_items (node_id);
