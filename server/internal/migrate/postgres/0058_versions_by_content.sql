-- How many old versions hold a stored content: asked, with everything that writes waiting, for each content that may
-- be cleared away. Without this every old version there is was gone through for each of them.
CREATE INDEX node_versions_by_content ON node_versions (content_hash);
