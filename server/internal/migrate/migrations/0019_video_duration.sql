-- How long a video runs, read from its own header (MP4 and QuickTime), so lists can show it.
ALTER TABLE photo_facts ADD COLUMN duration_ms INTEGER;
