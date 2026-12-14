-- Deleting for good goes on in the background (ADR 0053). What was asked for is here until its rows and its
-- files are gone, so that a restart goes on with it; its node has trashed_at 0 meanwhile, which no list, no
-- search and no restore sees. path is where its files are, empty when there are none. No reference to the
-- account: the files are to go also when the account goes first.
CREATE TABLE deletions (
    node_id  TEXT   PRIMARY KEY,
    owner_id TEXT   NOT NULL,
    path     TEXT   NOT NULL,
    asked_at BIGINT NOT NULL
);
CREATE INDEX deletions_owner ON deletions (owner_id);
