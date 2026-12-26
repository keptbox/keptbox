-- What each phone of a person backs up, as its app wrote it down, so that a new phone can offer the same (ADR 0110).
CREATE TABLE phones (
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    id         TEXT NOT NULL,
    name       TEXT NOT NULL,
    folders    TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, id)
);
