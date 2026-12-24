-- The locked folder (ADR 0064). A file in it is a node with trashed_at -1: every list wants NULL, and the trash
-- with all that empties it wants more than 0, so neither sees it. parent_id is the folder it goes back to.
CREATE TABLE locked_items (
    node_id   TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    parent_id TEXT    REFERENCES nodes (id) ON DELETE SET NULL,
    locked_at INTEGER NOT NULL
);
CREATE INDEX locked_items_parent ON locked_items (parent_id);

-- An upload that goes straight there, seen in no list on the way.
ALTER TABLE upload_sessions ADD COLUMN locked INTEGER NOT NULL DEFAULT 0 CHECK (locked IN (0, 1));

-- What opens the locked folder in the app without the password: a hash of the key that phone keeps behind its
-- screen lock. It is the session's own and ends with it.
ALTER TABLE sessions ADD COLUMN locked_key TEXT;

-- An entry the history does not show: that something went into the locked folder, or was deleted there. Once its node is
-- gone nothing else would tell it from any other. The other devices still read it.
ALTER TABLE change_log ADD COLUMN quiet INTEGER NOT NULL DEFAULT 0 CHECK (quiet IN (0, 1));
