-- On this day shows videos too (2026-11-12). Their day was left out on purpose until now; it comes from
-- when they were made, as the file says (UTC, so one made near midnight may fall on the day beside).
UPDATE photo_facts
SET taken_day = CAST(strftime('%m', taken_at / 1000, 'unixepoch') AS INTEGER) * 100
              + CAST(strftime('%d', taken_at / 1000, 'unixepoch') AS INTEGER)
WHERE taken_day IS NULL AND taken_at IS NOT NULL AND duration_ms IS NOT NULL;
