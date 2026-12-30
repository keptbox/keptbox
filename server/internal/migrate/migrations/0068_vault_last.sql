-- The last revision of a vault that was deleted: the next one goes on after it, whatever the clock says by then (0067).
ALTER TABLE users ADD COLUMN vault_last INTEGER NOT NULL DEFAULT 0;
