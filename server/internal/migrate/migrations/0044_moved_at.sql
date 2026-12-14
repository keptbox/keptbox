-- When a file or folder last came to the folder it is in from another, empty when it never did. What was
-- deleted from a folder before that folder was shared, or before it was moved into a shared one, is its
-- owner's alone: the people in the folder neither see it nor bring it back.
ALTER TABLE nodes ADD COLUMN moved_at INTEGER;
