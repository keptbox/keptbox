-- Search inside PDFs (2026-12-06): PDFs were noted as read with no text. Forgotten here, so that the
-- indexer reads them again, now with pdftotext where it is installed. Those with text are left alone.
DELETE FROM content_index
WHERE doc IS NULL
  AND node_id IN (SELECT id FROM nodes WHERE kind = 'file' AND lower(name) LIKE '%.pdf');
