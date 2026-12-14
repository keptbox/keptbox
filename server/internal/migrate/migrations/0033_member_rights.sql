-- What a member of a shared folder may do, as four tick boxes (K712): viewing always; adding, editing
-- (rename, move, replace, an older version back) and deleting each on its own. can_change stays the
-- editing one. Members so far keep what they had: one who could change could also delete.
ALTER TABLE shared_folders ADD COLUMN can_add INTEGER NOT NULL DEFAULT 1 CHECK (can_add IN (0, 1));
ALTER TABLE shared_folders ADD COLUMN can_delete INTEGER NOT NULL DEFAULT 1 CHECK (can_delete IN (0, 1));
UPDATE shared_folders SET can_delete = can_change;
