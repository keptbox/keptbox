-- What others sent through one's open links (ADR 0079) is said until it is seen: up to which line of the change log.
ALTER TABLE users ADD COLUMN arrivals_seen INTEGER NOT NULL DEFAULT 0;
