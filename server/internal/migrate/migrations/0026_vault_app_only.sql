-- The vault only in the app (ADR 0017, 2026-11-12): while set, browser sessions get no vault header
-- and cannot write one. The web app's code comes from the server; the app's does not.
ALTER TABLE vault ADD COLUMN app_only INTEGER NOT NULL DEFAULT 0 CHECK (app_only IN (0, 1));
