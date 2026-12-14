-- A folder shared with one may show its photos and videos in one's Photos (K718): one's own choice,
-- per folder, off until switched on.
ALTER TABLE shared_folders ADD COLUMN in_photos INTEGER NOT NULL DEFAULT 0 CHECK (in_photos IN (0, 1));
