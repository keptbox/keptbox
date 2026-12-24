-- How often a link was opened and when last, for its owner. Never by whom: no address and no browser is kept.
ALTER TABLE share_links ADD COLUMN open_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE share_links ADD COLUMN opened_at BIGINT;
