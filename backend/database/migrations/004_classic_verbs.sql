-- Dual-menu registration: every program also owns a classic static verb
-- (HKCU\Software\Classes\<root>\shell\<verb>) so the same item appears in
-- the classic menu. classic_disabled hides it there independently.
ALTER TABLE context_programs ADD COLUMN classic_verb TEXT NOT NULL DEFAULT '';
ALTER TABLE context_programs ADD COLUMN classic_disabled INTEGER NOT NULL DEFAULT 0;
