-- Videos read before their date was looked at are read again by the background pass.
DELETE FROM photo_facts WHERE duration_ms IS NOT NULL AND taken_at IS NULL;
