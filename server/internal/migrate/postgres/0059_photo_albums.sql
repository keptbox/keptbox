-- The album of the phone a photo is of (ADR 0107), where its folder may not say so: photos of all albums can lie together, by
-- date. An upload brings it along; putting photos into other folders keeps it.
CREATE TABLE photo_albums (
    node_id TEXT PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    album   TEXT NOT NULL
);
ALTER TABLE upload_sessions ADD COLUMN album TEXT NOT NULL DEFAULT '';
