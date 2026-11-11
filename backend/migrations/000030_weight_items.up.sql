-- Items sold by weight (sweets, pedas ...): the menu price is per 1 Kg and the customer asks for
-- 100 g, 250 g, 500 g, or "Rs 100 worth". The order line keeps what was ordered:
--   weight_g      grams given
--   rate_per_kg   the price per kg at that time (paise)
--   unit_price    the AMOUNT of this line (paise), quantity stays 1, so every existing total still works.

ALTER TABLE items ADD COLUMN sold_by text NOT NULL DEFAULT 'unit' CHECK (sold_by IN ('unit','weight'));

ALTER TABLE order_items ADD COLUMN weight_g int CHECK (weight_g IS NULL OR weight_g > 0);
ALTER TABLE order_items ADD COLUMN rate_per_kg bigint CHECK (rate_per_kg IS NULL OR rate_per_kg >= 0);
