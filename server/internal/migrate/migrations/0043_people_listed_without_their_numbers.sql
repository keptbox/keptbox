-- The People list counts each person's photos and picks their best face: through this index it does so
-- without reading the faces' rows, each of which holds a face's numbers (2 KB). Those rows took seconds
-- to read on a server's hard disk with 761 people (the owner, 2026-12-12).
CREATE INDEX faces_person_listed ON faces (person_id, node_id, score, w, id);
