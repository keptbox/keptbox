-- A link can be for one account only: the person it was shared with. It is
-- then useless to anyone else, signed in or not. See ADR 0015.
ALTER TABLE share_links ADD COLUMN recipient_id TEXT REFERENCES users (id) ON DELETE CASCADE;
CREATE INDEX share_links_recipient ON share_links (recipient_id) WHERE recipient_id IS NOT NULL;
