ALTER TABLE removed_menu_items ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0;

-- Existing entries keep the 14-day deadline they had before this setting.
UPDATE removed_menu_items SET expires_at = removed_at + 1209600000;
CREATE INDEX removed_menu_items_by_expiry ON removed_menu_items (expires_at);
