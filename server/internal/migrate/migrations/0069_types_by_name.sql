-- Photos, films and sounds that came to a server whose system has no list of types: they were kept as bytes of no kind, and so an iPhone's photos
-- were not looked through for faces and text, and some cameras' raw ones were in no photo list (filetypes.TypeOf).
UPDATE nodes SET mime = CASE lower(substr(name, length(rtrim(name, replace(name, '.', ''))) + 1))
  WHEN 'heic' THEN 'image/heif' WHEN 'heif' THEN 'image/heif' WHEN 'avif' THEN 'image/avif' WHEN 'jxl' THEN 'image/jxl'
  WHEN 'tif' THEN 'image/tiff' WHEN 'tiff' THEN 'image/tiff' WHEN 'bmp' THEN 'image/bmp' WHEN 'dng' THEN 'image/x-adobe-dng'
  WHEN 'cr2' THEN 'image/x-canon-cr2' WHEN 'cr3' THEN 'image/x-canon-cr3' WHEN 'crw' THEN 'image/x-canon-crw' WHEN 'nef' THEN 'image/x-nikon-nef'
  WHEN 'nrw' THEN 'image/x-nikon-nrw' WHEN 'arw' THEN 'image/x-sony-arw' WHEN 'srf' THEN 'image/x-sony-srf' WHEN 'sr2' THEN 'image/x-sony-sr2'
  WHEN 'raf' THEN 'image/x-fuji-raf' WHEN 'orf' THEN 'image/x-olympus-orf' WHEN 'rw2' THEN 'image/x-panasonic-rw2' WHEN 'pef' THEN 'image/x-pentax-pef'
  WHEN 'srw' THEN 'image/x-samsung-srw' WHEN 'rwl' THEN 'image/x-panasonic-rw2' WHEN 'x3f' THEN 'image/x-sigma-x3f' WHEN 'jpe' THEN 'image/jpeg'
  WHEN 'jfif' THEN 'image/jpeg' WHEN 'm4v' THEN 'video/mp4' WHEN 'mov' THEN 'video/quicktime' WHEN '3gp' THEN 'video/3gpp'
  WHEN '3g2' THEN 'video/3gpp2' WHEN 'mkv' THEN 'video/matroska' WHEN 'avi' THEN 'video/vnd.avi' WHEN 'mpg' THEN 'video/mpeg'
  WHEN 'mpeg' THEN 'video/mpeg' WHEN 'mts' THEN 'video/mp2t' WHEN 'm2ts' THEN 'video/mp2t' WHEN 'wmv' THEN 'video/x-ms-wmv'
  WHEN 'flv' THEN 'video/x-flv' WHEN 'ogv' THEN 'video/ogg' WHEN 'm4a' THEN 'audio/mp4' WHEN 'm4b' THEN 'audio/x-m4b'
  WHEN 'aac' THEN 'audio/aac' WHEN 'flac' THEN 'audio/flac' WHEN 'oga' THEN 'audio/ogg' WHEN 'opus' THEN 'audio/ogg'
  WHEN 'wma' THEN 'audio/x-ms-wma' WHEN 'aif' THEN 'audio/x-aiff' WHEN 'aiff' THEN 'audio/x-aiff' WHEN 'mid' THEN 'audio/midi'
  WHEN 'midi' THEN 'audio/midi' WHEN 'amr' THEN 'audio/AMR'
  END
WHERE kind = 'file' AND (mime IS NULL OR mime = 'application/octet-stream') AND name LIKE '%.%'
  AND lower(substr(name, length(rtrim(name, replace(name, '.', ''))) + 1)) IN ('heic', 'heif', 'avif', 'jxl', 'tif', 'tiff', 'bmp', 'dng', 'cr2', 'cr3', 'crw', 'nef', 'nrw', 'arw', 'srf', 'sr2', 'raf', 'orf', 'rw2', 'pef', 'srw', 'rwl', 'x3f', 'jpe', 'jfif', 'm4v', 'mov', '3gp', '3g2', 'mkv', 'avi', 'mpg', 'mpeg', 'mts', 'm2ts', 'wmv', 'flv', 'ogv', 'm4a', 'm4b', 'aac', 'flac', 'oga', 'opus', 'wma', 'aif', 'aiff', 'mid', 'midi', 'amr');
