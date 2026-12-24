-- An upload that is not to make a second file when the very same one is there under its name already: one sent
-- again by a program that was cut off, while the server was still finishing the first.
ALTER TABLE upload_sessions ADD COLUMN once INTEGER NOT NULL DEFAULT 0 CHECK (once IN (0, 1));
