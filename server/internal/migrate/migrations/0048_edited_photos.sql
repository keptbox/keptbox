-- How long a photo was as it came, once it is edited here (ADR 0066): a phone knows its own copy by its length.
ALTER TABLE nodes ADD COLUMN edited_from INTEGER;
