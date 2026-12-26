-- The number of a song and of its disc was lost when a zero stood behind it, as much is written. Those without one are read
-- once more; until then each keeps what is known of it.
UPDATE nodes SET facts_rev = 0 WHERE kind = 'file' AND category = 'audio' AND id IN (SELECT node_id FROM songs WHERE track = 0 OR disc = 0);
