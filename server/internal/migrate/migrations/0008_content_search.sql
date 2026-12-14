-- Search inside files (ADR 0016). content_index says which revision of each
-- file has been read; doc is its row in content_fts, or NULL if it holds no
-- text to search. Rows of deleted files go with them.
CREATE VIRTUAL TABLE content_fts USING fts5(body, tokenize = 'unicode61 remove_diacritics 2');

CREATE TABLE content_index (
    node_id TEXT    PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    rev     INTEGER NOT NULL,
    doc     INTEGER
);

CREATE TRIGGER content_index_gone AFTER DELETE ON content_index WHEN OLD.doc IS NOT NULL BEGIN
    DELETE FROM content_fts WHERE rowid = OLD.doc;
END;
