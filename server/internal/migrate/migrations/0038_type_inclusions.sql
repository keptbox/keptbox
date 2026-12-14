-- Folders a kind's list is kept to (2026-12-05, the owner: leaving out folder after folder was tiring):
-- when a person has any for a kind, that list shows only what is inside them, less what is left out
-- (type_exclusions). None: the whole tree, as before.
CREATE TABLE type_inclusions (
    user_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category  TEXT NOT NULL,
    folder_id TEXT NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, category, folder_id)
);
