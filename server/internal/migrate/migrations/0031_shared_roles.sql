-- A shared folder's member may add only, or also change and delete (2026-11-13, K603); and may keep
-- the folder among their own files ("Add to My files"), which is theirs to choose, never the owner's.
-- Members from before could do everything, and keep that.
ALTER TABLE shared_folders ADD COLUMN can_change INTEGER NOT NULL DEFAULT 1 CHECK (can_change IN (0, 1));
ALTER TABLE shared_folders ADD COLUMN in_my_files INTEGER NOT NULL DEFAULT 0 CHECK (in_my_files IN (0, 1));
