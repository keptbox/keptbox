-- Which vault this is: one begun after another was deleted has a higher number, and its revisions go on from there. A device that still holds the
-- one before can then be told.
ALTER TABLE vault ADD COLUMN began INTEGER NOT NULL DEFAULT 1;
