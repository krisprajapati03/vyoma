-- Role limit for discounts, set per outlet by the owner. Basis points of the bill subtotal (1000 = 10%).
-- Default 10000 (100%) = no limit, so existing restaurants behave exactly as before until the owner sets one.
-- The owner is never limited.
ALTER TABLE outlets ADD COLUMN cashier_max_discount_bp int NOT NULL DEFAULT 10000 CHECK (cashier_max_discount_bp BETWEEN 0 AND 10000);
ALTER TABLE outlets ADD COLUMN manager_max_discount_bp int NOT NULL DEFAULT 10000 CHECK (manager_max_discount_bp BETWEEN 0 AND 10000);
