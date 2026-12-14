-- Previews are made ahead of being looked at. prepared_rev says of which revision; thumbhash is a very
-- small picture of the photo, drawn at once while the real one comes.
ALTER TABLE photo_facts ADD COLUMN prepared_rev INTEGER NOT NULL DEFAULT 0;
ALTER TABLE photo_facts ADD COLUMN thumbhash TEXT;
