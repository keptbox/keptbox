-- The kinds of files an upload link takes (ADR 0112), with spaces between: media, documents, or endings such as .pdf.
-- NULL is every kind.
ALTER TABLE share_links ADD COLUMN upload_types TEXT;
