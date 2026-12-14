-- Names of the people in a photo, as another program had them (Immich, ADR 0057): where the face is, 0 to 1
-- of the picture's width and height, or no place when it did not say. A face found here in that place takes
-- the name, now or when the photo is read; nothing else reads them. They go with the photo.
CREATE TABLE face_hints (
    node_id TEXT NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    name    TEXT NOT NULL,
    x       DOUBLE PRECISION,
    y       DOUBLE PRECISION,
    w       DOUBLE PRECISION,
    h       DOUBLE PRECISION
);
CREATE INDEX face_hints_node ON face_hints (node_id);
