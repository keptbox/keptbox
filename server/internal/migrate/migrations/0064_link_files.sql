-- How many files came through an upload link: files that take no room are not held back by any limit on room.
ALTER TABLE share_links ADD COLUMN uploaded_files INTEGER NOT NULL DEFAULT 0;
