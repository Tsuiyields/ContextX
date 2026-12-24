CREATE TABLE removed_menu_items (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('program', 'verb', 'shellex')),
    name TEXT NOT NULL,
    detail TEXT NOT NULL,
    payload TEXT NOT NULL,
    removed_at INTEGER NOT NULL
);

CREATE INDEX removed_menu_items_by_date ON removed_menu_items (removed_at);
