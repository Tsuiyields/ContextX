-- Dynamic per-program packages: each custom menu item gets its own sparse
-- package (Identity + DisplayName + CLSID), registered on creation.
ALTER TABLE context_programs ADD COLUMN clsid TEXT NOT NULL DEFAULT '';
ALTER TABLE context_programs ADD COLUMN package_name TEXT NOT NULL DEFAULT '';
ALTER TABLE context_programs ADD COLUMN package_version TEXT NOT NULL DEFAULT '1.0.0.0';
