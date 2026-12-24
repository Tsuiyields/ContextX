-- Group programs (native submenu via EnumSubCommands): one slot, N children.
ALTER TABLE context_programs ADD COLUMN is_group INTEGER NOT NULL DEFAULT 0;
ALTER TABLE context_programs ADD COLUMN children_json TEXT NOT NULL DEFAULT '';
