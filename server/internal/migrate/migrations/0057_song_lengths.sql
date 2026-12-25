-- How long a song plays, in milliseconds. Those read before are read once more; until then each keeps what is known of it.
ALTER TABLE songs ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
UPDATE nodes SET facts_rev = 0 WHERE kind = 'file' AND category = 'audio';
