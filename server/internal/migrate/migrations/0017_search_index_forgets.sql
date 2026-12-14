-- A delete really takes words out of the search index, instead of marking them
-- until the next merge: a file deleted for good must not stay readable there.
INSERT INTO content_fts (content_fts, rank) VALUES ('secure-delete', 1);
