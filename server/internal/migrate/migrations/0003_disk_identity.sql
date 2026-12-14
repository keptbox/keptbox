-- What KeptCloud last saw on disk for each node, so the scanner can tell
-- changes made outside KeptCloud (SMB, rsync, a file manager) from its own,
-- and recognise a moved file by its inode instead of seeing delete + create.
-- NULL means "not recorded yet"; the scanner fills it in without a revision.
ALTER TABLE nodes ADD COLUMN disk_ino INTEGER;
ALTER TABLE nodes ADD COLUMN disk_mtime INTEGER; -- nanoseconds

-- Files whose content hash is still being computed (added outside KeptCloud).
CREATE INDEX nodes_unhashed ON nodes (owner_id) WHERE kind = 'file' AND content_hash IS NULL;
