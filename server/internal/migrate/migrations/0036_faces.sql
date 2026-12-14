-- Faces in one's own photos (K1711, ADR 0039). A person is a group of faces of one owner, named or not; its
-- sum is the sum of its faces' numbers (128 float32, little-endian), whose direction is the person's face.
CREATE TABLE people (
    id         TEXT    PRIMARY KEY,
    owner_id   TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL DEFAULT '',
    hidden     INTEGER NOT NULL DEFAULT 0,
    sum        BLOB    NOT NULL,
    faces      INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);
CREATE INDEX people_owner ON people (owner_id);

-- A face found in a photo, where it is (0 to 1 of the picture's width and height) and its numbers. One the
-- owner took out of a person stays out: it is not grouped again by itself.
CREATE TABLE faces (
    id        TEXT    PRIMARY KEY,
    node_id   TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    owner_id  TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    person_id TEXT    REFERENCES people (id) ON DELETE SET NULL,
    x         REAL    NOT NULL,
    y         REAL    NOT NULL,
    w         REAL    NOT NULL,
    h         REAL    NOT NULL,
    score     REAL    NOT NULL,
    embedding BLOB    NOT NULL,
    removed   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX faces_node ON faces (node_id);
CREATE INDEX faces_person ON faces (person_id);

-- Photos read already, at their revision, faces or none.
CREATE TABLE face_scans (
    node_id TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    rev     INTEGER NOT NULL
);
