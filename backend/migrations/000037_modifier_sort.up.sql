-- Variants (Half / Full) and add-ons (modifiers) already have tables since migration 2.
-- Add-on groups and their options get a sort order so the owner decides how they are listed.
ALTER TABLE modifier_groups ADD COLUMN sort_order int NOT NULL DEFAULT 0;
ALTER TABLE modifiers       ADD COLUMN sort_order int NOT NULL DEFAULT 0;
