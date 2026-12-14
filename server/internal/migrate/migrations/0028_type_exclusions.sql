-- Folders left out of a kind's list (2026-11-12): voice recordings out of Audio, say. Only that list:
-- the files stay where they are, and the other lists and searches still have them.
CREATE TABLE type_exclusions (
    user_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category  TEXT NOT NULL,
    folder_id TEXT NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, category, folder_id)
);
