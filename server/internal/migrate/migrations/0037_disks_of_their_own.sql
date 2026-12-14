-- Disks of their own (ADR 0044): who may reach a disk and how, how it shows, a limit for those who write.
CREATE TABLE disks (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    layout      TEXT    NOT NULL CHECK (layout IN ('shared', 'each')),
    owner_id    TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    in_photos   INTEGER NOT NULL DEFAULT 0 CHECK (in_photos IN (0, 1)),
    limit_bytes INTEGER,
    created_at  INTEGER NOT NULL
);

CREATE TABLE disk_access (
    disk_id     TEXT    NOT NULL REFERENCES disks (id) ON DELETE CASCADE,
    user_id     TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    can_write   INTEGER NOT NULL DEFAULT 0 CHECK (can_write IN (0, 1)),
    limit_bytes INTEGER,
    PRIMARY KEY (disk_id, user_id)
);

-- Each account's view of a disk: the shared layout's owner, or one per person in the folder-each layout.
ALTER TABLE attached_disks ADD COLUMN disk_id TEXT REFERENCES disks (id) ON DELETE CASCADE;
ALTER TABLE attached_disks ADD COLUMN writable INTEGER NOT NULL DEFAULT 0 CHECK (writable IN (0, 1));

-- Who put a file on a disk through KeptBox: what counts towards their limit there. NULL elsewhere.
ALTER TABLE nodes ADD COLUMN added_by TEXT;
-- A file on a disk that is not hashed in the background: a big disk would be read whole, for days.
ALTER TABLE nodes ADD COLUMN unhashed INTEGER NOT NULL DEFAULT 0 CHECK (unhashed IN (0, 1));

-- The disks attached before: each a shared-layout disk its one person reads, as it was.
INSERT INTO disks (id, name, path, layout, owner_id, in_photos, limit_bytes, created_at)
    SELECT id, name, path, 'shared', user_id, 1, NULL, created_at FROM attached_disks;
INSERT INTO disk_access (disk_id, user_id, can_write, limit_bytes)
    SELECT id, user_id, 0, NULL FROM attached_disks;
UPDATE attached_disks SET disk_id = id;
