-- Lists that open at once, however many files there are (ADR 0052). A kind's list, the Photos page and the
-- storage page used to read every file of the account and sort them all to show the first part.

-- What kind of file it is: drive.Category, from the name's ending, else the type. The database works it
-- out itself, so that no write can forget it; TestCategoryColumn holds the two to the same answer.
ALTER TABLE nodes ADD COLUMN category TEXT GENERATED ALWAYS AS (
  CASE WHEN kind <> 'file' THEN NULL ELSE
  CASE CASE WHEN instr(name, '.') > 0 THEN lower(substr(name, length(rtrim(name, replace(name, '.', ''))) + 1)) ELSE '' END
    WHEN 'jpg' THEN 'images' WHEN 'jpeg' THEN 'images' WHEN 'png' THEN 'images' WHEN 'gif' THEN 'images' WHEN 'webp' THEN 'images'
    WHEN 'avif' THEN 'images' WHEN 'heic' THEN 'images' WHEN 'heif' THEN 'images' WHEN 'bmp' THEN 'images' WHEN 'tif' THEN 'images'
    WHEN 'tiff' THEN 'images' WHEN 'svg' THEN 'images' WHEN 'ico' THEN 'images' WHEN 'psd' THEN 'images' WHEN 'raw' THEN 'images'
    WHEN 'dng' THEN 'images' WHEN 'cr2' THEN 'images' WHEN 'nef' THEN 'images' WHEN 'arw' THEN 'images'
    WHEN 'mp4' THEN 'videos' WHEN 'm4v' THEN 'videos' WHEN 'mkv' THEN 'videos' WHEN 'mov' THEN 'videos' WHEN 'webm' THEN 'videos'
    WHEN 'avi' THEN 'videos' WHEN 'wmv' THEN 'videos' WHEN 'flv' THEN 'videos' WHEN 'mpg' THEN 'videos' WHEN 'mpeg' THEN 'videos'
    WHEN '3gp' THEN 'videos'
    WHEN 'mp3' THEN 'audio' WHEN 'flac' THEN 'audio' WHEN 'wav' THEN 'audio' WHEN 'ogg' THEN 'audio' WHEN 'oga' THEN 'audio'
    WHEN 'm4a' THEN 'audio' WHEN 'aac' THEN 'audio' WHEN 'wma' THEN 'audio' WHEN 'opus' THEN 'audio' WHEN 'mid' THEN 'audio'
    WHEN 'midi' THEN 'audio'
    WHEN 'pdf' THEN 'documents' WHEN 'doc' THEN 'documents' WHEN 'docx' THEN 'documents' WHEN 'odt' THEN 'documents' WHEN 'rtf' THEN 'documents'
    WHEN 'txt' THEN 'documents' WHEN 'md' THEN 'documents' WHEN 'pages' THEN 'documents' WHEN 'xls' THEN 'documents' WHEN 'xlsx' THEN 'documents'
    WHEN 'ods' THEN 'documents' WHEN 'csv' THEN 'documents' WHEN 'tsv' THEN 'documents' WHEN 'numbers' THEN 'documents' WHEN 'ppt' THEN 'documents'
    WHEN 'pptx' THEN 'documents' WHEN 'odp' THEN 'documents' WHEN 'epub' THEN 'documents' WHEN 'mobi' THEN 'documents' WHEN 'azw3' THEN 'documents'
    WHEN 'fb2' THEN 'documents' WHEN 'djvu' THEN 'documents'
    WHEN 'zip' THEN 'archives' WHEN 'rar' THEN 'archives' WHEN '7z' THEN 'archives' WHEN 'tar' THEN 'archives' WHEN 'gz' THEN 'archives'
    WHEN 'tgz' THEN 'archives' WHEN 'bz2' THEN 'archives' WHEN 'xz' THEN 'archives' WHEN 'zst' THEN 'archives' WHEN 'lz4' THEN 'archives'
    WHEN 'cab' THEN 'archives'
    ELSE CASE
      WHEN substr(mime, 1, 6) = 'image/' THEN 'images'
      WHEN substr(mime, 1, 6) = 'video/' THEN 'videos'
      WHEN substr(mime, 1, 6) = 'audio/' THEN 'audio'
      WHEN substr(mime, 1, 5) = 'text/' OR mime = 'application/pdf' THEN 'documents'
      ELSE 'other' END
  END END) VIRTUAL;

-- What photo_facts says of it, beside the file itself: which revision was read, and when it was taken.
-- Written together with photo_facts (storeFacts). shown_at is the date Photos goes by.
ALTER TABLE nodes ADD COLUMN facts_rev INTEGER NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN taken_at INTEGER;
ALTER TABLE nodes ADD COLUMN shown_at INTEGER GENERATED ALWAYS AS (CASE WHEN facts_rev = rev THEN coalesce(taken_at, mtime) ELSE mtime END) VIRTUAL;
UPDATE nodes SET facts_rev = p.rev, taken_at = p.taken_at FROM photo_facts p WHERE p.node_id = nodes.id;

-- Each order a list can be in, with the folder: which files are in folders that show is told from the
-- index alone (kind and trashed_at are in it for that: SQLite reads the file's row for them otherwise).
CREATE INDEX nodes_by_date ON nodes (owner_id, category, mtime, name, id, parent_id, kind, trashed_at) WHERE kind = 'file' AND trashed_at IS NULL;
CREATE INDEX nodes_by_size ON nodes (owner_id, category, size, name, id, parent_id, kind, trashed_at) WHERE kind = 'file' AND trashed_at IS NULL;
CREATE INDEX nodes_by_shown ON nodes (owner_id, category, shown_at, id, parent_id, kind, trashed_at) WHERE kind = 'file' AND trashed_at IS NULL;
CREATE INDEX nodes_by_content ON nodes (owner_id, content_hash, size, id, parent_id, kind, trashed_at) WHERE kind = 'file' AND trashed_at IS NULL AND content_hash IS NOT NULL;
-- The folders alone, to walk them without their files.
CREATE INDEX nodes_folders ON nodes (parent_id, id, owner_id, name, kind, trashed_at) WHERE kind = 'dir' AND trashed_at IS NULL;

-- What waits for the background work: looked for every few seconds while files come in, and that read
-- every file each time.
CREATE INDEX nodes_facts_waiting ON nodes (id) WHERE kind = 'file' AND trashed_at IS NULL AND facts_rev <> rev AND category IN ('images', 'videos');
CREATE INDEX photo_facts_waiting ON photo_facts (taken_at) WHERE prepared_rev <> rev;
