-- ContextX initial schema (DEVELOPMENT.md §5).
-- Slot registry is pre-seeded with 8 slots: the multi-identity design
-- (Phase 3 experiments) maps one sparse package per slot, so allocated
-- rows correspond to registered packages.

CREATE TABLE IF NOT EXISTS context_programs (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    executable TEXT NOT NULL,
    arguments TEXT NOT NULL DEFAULT '',
    working_directory TEXT NOT NULL DEFAULT '',
    icon_path TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    slot_id INTEGER UNIQUE,
    multi_file_mode TEXT NOT NULL DEFAULT 'all' CHECK (multi_file_mode IN ('all', 'first', 'disabled')),
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS context_program_scopes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    program_id TEXT NOT NULL,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('file', 'directory', 'background')),
    enabled INTEGER NOT NULL DEFAULT 1,
    FOREIGN KEY (program_id) REFERENCES context_programs (id) ON DELETE CASCADE,
    UNIQUE (program_id, scope_type)
);

CREATE TABLE IF NOT EXISTS context_program_extensions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    program_id TEXT NOT NULL,
    extension TEXT NOT NULL,
    FOREIGN KEY (program_id) REFERENCES context_programs (id) ON DELETE CASCADE,
    UNIQUE (program_id, extension)
);

CREATE TABLE IF NOT EXISTS context_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS context_slot_registry (
    slot_id INTEGER PRIMARY KEY,
    program_id TEXT UNIQUE,
    allocated INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (program_id) REFERENCES context_programs (id) ON DELETE SET NULL
);

INSERT OR IGNORE INTO context_settings (key, value) VALUES
    ('max_slots', '8'),
    ('enable_file_menu', 'true'),
    ('enable_directory_menu', 'true'),
    ('enable_background_menu', 'true'),
    ('config_revision', '0');

INSERT OR IGNORE INTO context_slot_registry (slot_id, allocated) VALUES
    (1, 0), (2, 0), (3, 0), (4, 0),
    (5, 0), (6, 0), (7, 0), (8, 0);
