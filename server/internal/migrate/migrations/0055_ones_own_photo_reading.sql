-- Whether faces are looked for and text is read in one's own photos (ADR 0082): each person's own choice.
ALTER TABLE users ADD COLUMN find_people INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN read_texts INTEGER NOT NULL DEFAULT 1;
