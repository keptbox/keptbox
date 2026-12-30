-- Who began to turn two-factor sign-in on, and when: only that session ends it, and soon.
ALTER TABLE totp ADD COLUMN started_by TEXT;
ALTER TABLE totp ADD COLUMN started_at INTEGER;
