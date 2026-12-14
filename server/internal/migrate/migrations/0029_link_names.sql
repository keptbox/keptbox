-- A shared link can have a name of its own, to tell links apart in the list (2026-11-13, K602).
ALTER TABLE share_links ADD COLUMN name TEXT;
