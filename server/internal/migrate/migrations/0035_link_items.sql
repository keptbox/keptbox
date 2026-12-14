-- One link for several items (K813). The link's node_id is the first of them; the items, in order,
-- are here. A link with no rows here shows its one node, as before.
CREATE TABLE share_link_items (
    link_id  TEXT    NOT NULL REFERENCES share_links (id) ON DELETE CASCADE,
    node_id  TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    PRIMARY KEY (link_id, node_id)
);
CREATE INDEX share_link_items_node ON share_link_items (node_id);
