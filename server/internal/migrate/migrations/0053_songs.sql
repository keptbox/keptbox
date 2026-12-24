-- What a song says about itself (ADR 0077): its title, who plays it, the album. As of revision rev; read in the background,
-- those waiting in an index of their own as the photos are (ADR 0052), by nodes.facts_rev.
CREATE TABLE songs (
    node_id      TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    rev          INTEGER NOT NULL,
    title        TEXT    NOT NULL DEFAULT '',
    artist       TEXT    NOT NULL DEFAULT '',
    album        TEXT    NOT NULL DEFAULT '',
    album_artist TEXT    NOT NULL DEFAULT '',
    track        INTEGER NOT NULL DEFAULT 0,
    disc         INTEGER NOT NULL DEFAULT 0,
    year         INTEGER NOT NULL DEFAULT 0,
    cover        INTEGER NOT NULL DEFAULT 0 CHECK (cover IN (0, 1))
);
CREATE INDEX nodes_songs_waiting ON nodes (id) WHERE kind = 'file' AND trashed_at IS NULL AND facts_rev <> rev AND category = 'audio';
