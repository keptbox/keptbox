-- The name of the last snapshot a backup wrote. A place whose listing leaves it out later is asked for it by its name (ADR 0125).
ALTER TABLE backup_jobs ADD COLUMN last_snapshot TEXT;
