-- SHA-256 of a revision once a phone has asked about it, so that looking through thousands again does not read
-- them all again. Never what a deletion relies on: for that the disk is read.
CREATE TABLE content_sums (
    node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    rev     INTEGER NOT NULL,
    sha256  TEXT NOT NULL
);
