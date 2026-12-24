-- What a photo says about itself for cleaning up (ADR 0068), read from its prepared preview: a rough hash of its
-- light and dark, close for photos that look alike, and how sharp it is (0 to 1000; NULL: nothing in it could tell).
-- look_rev is the revision looked at; kept_rev one the person said stays, which is not offered again.
ALTER TABLE photo_facts ADD COLUMN look_rev INTEGER NOT NULL DEFAULT 0;
ALTER TABLE photo_facts ADD COLUMN look INTEGER;
ALTER TABLE photo_facts ADD COLUMN sharp INTEGER;
ALTER TABLE photo_facts ADD COLUMN kept_rev INTEGER NOT NULL DEFAULT 0;
CREATE INDEX photo_facts_unlooked ON photo_facts (node_id) WHERE look_rev <> rev AND prepared_rev = rev;
