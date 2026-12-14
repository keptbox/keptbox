-- What a photo says about itself (EXIF): when it was taken and where. A file's own
-- date is when it reached the server, which says nothing of a phone's old pictures.
-- rev says which revision was read, also when it held nothing.
CREATE TABLE photo_facts (
    node_id   TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    rev       INTEGER NOT NULL,
    taken_at  INTEGER,
    taken_day INTEGER, -- month * 100 + day, as the camera's clock said
    lat       REAL,
    lon       REAL
);

CREATE INDEX photo_facts_day ON photo_facts (taken_day) WHERE taken_day IS NOT NULL;
