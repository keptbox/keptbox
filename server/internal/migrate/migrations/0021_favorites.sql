-- What each person marked with a heart. Per person: in a shared folder everyone has their own.
CREATE TABLE favorites (
    user_id    TEXT    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    node_id    TEXT    NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, node_id)
);
CREATE INDEX favorites_node ON favorites (node_id);
