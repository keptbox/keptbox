-- The text in photos (ADR 0071) goes into the index the documents' text is in. looked_rev is the photo's revision that
-- was looked at for text, found or not; 0 for one that was not, and for other files.
ALTER TABLE content_index ADD COLUMN looked_rev INTEGER NOT NULL DEFAULT 0;
