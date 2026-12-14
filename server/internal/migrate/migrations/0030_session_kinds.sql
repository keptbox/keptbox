-- Whether a session is the app's, decided when it is made (review F1, 2026-11-13). "Only in the app"
-- for the vault goes by this, not by how a request carries its token: a browser's cookie sent as a
-- Bearer token is still a browser's session. Sessions the app made before said so in their User-Agent.
ALTER TABLE sessions ADD COLUMN app INTEGER NOT NULL DEFAULT 0 CHECK (app IN (0, 1));
UPDATE sessions SET app = 1 WHERE user_agent LIKE 'KeptBox Android%';
