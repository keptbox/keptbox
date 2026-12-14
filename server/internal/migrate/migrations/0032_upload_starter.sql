-- Who started an upload in a shared folder, if not its owner (review S3): only they may continue or
-- cancel it. NULL: the owner's own, or one made before this.
ALTER TABLE upload_sessions ADD COLUMN started_by TEXT;
