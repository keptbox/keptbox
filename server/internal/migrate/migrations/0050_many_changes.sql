-- A warning when many files change or go in a short time, not by the person's own hand (ADR 0070): through what a
-- change came ('' = by hand, in the web or the app), and how many files it was, for a folder that went. Then until
-- when the person has seen it.
ALTER TABLE change_log ADD COLUMN via TEXT NOT NULL DEFAULT '';
ALTER TABLE change_log ADD COLUMN files INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN alarm_seen INTEGER NOT NULL DEFAULT 0;
CREATE INDEX change_log_via ON change_log (owner_id, at) WHERE via <> '';
