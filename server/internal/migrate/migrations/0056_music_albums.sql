-- Albums of songs (ADR 0094), beside those of photos. A song has its place in the order it was put in or arranged to.
ALTER TABLE albums ADD COLUMN kind TEXT NOT NULL DEFAULT 'photos' CHECK (kind IN ('photos', 'music'));
ALTER TABLE album_items ADD COLUMN place INTEGER NOT NULL DEFAULT 0;
