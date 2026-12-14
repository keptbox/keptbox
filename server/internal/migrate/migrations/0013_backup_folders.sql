-- Which folders go in a backup: a JSON list of node IDs, NULL for everything.
ALTER TABLE backup_settings ADD COLUMN folders TEXT;
