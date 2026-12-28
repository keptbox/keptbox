-- The second half of a browser's session, as a hash: the key of the page it belongs to (ADR 0114). NULL for a session of the app, the
-- desktop program or a script, and for one from before there were such keys.
ALTER TABLE sessions ADD COLUMN page_key TEXT;
