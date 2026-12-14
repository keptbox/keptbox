-- Deleting for good goes on in the background (ADR 0053). What was asked for is here until its rows and its
-- files are gone, so that a restart goes on with it; its node has trashed_at 0 meanwhile, which no list, no
-- search and no restore sees. path is where its files are, empty when there are none. No reference to the
-- account: the files are to go also when the account goes first.
CREATE TABLE deletions (
    node_id  TEXT    PRIMARY KEY,
    owner_id TEXT    NOT NULL,
    path     TEXT    NOT NULL,
    asked_at INTEGER NOT NULL
);
CREATE INDEX deletions_owner ON deletions (owner_id);

-- The words of a deleted text are no longer overwritten one at a time within the deletion, which held up
-- every other write for minutes (migration 0017). They are marked, and the index is then written anew in
-- short steps, which leaves them nowhere (Drive.ForgetWords). due counts what waits for that.
INSERT INTO content_fts (content_fts, rank) VALUES ('secure-delete', 0);
CREATE TABLE content_fts_due (due INTEGER NOT NULL);
INSERT INTO content_fts_due (due) VALUES (0);
DROP TRIGGER content_index_gone;
CREATE TRIGGER content_index_gone AFTER DELETE ON content_index WHEN OLD.doc IS NOT NULL BEGIN
    DELETE FROM content_fts WHERE rowid = OLD.doc;
    UPDATE content_fts_due SET due = due + 1;
END;
