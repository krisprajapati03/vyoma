-- Business type (decided in the CRM when a lead becomes a customer) and barcode scanning for kirana shops.
-- restaurant = hotel / restaurant (tables, KOT). kirana = grocery / retail shop (barcode scanning, counter billing).
ALTER TABLE core.brands
  ADD COLUMN business_type text NOT NULL DEFAULT 'restaurant' CHECK (business_type IN ('restaurant','kirana'));

-- One barcode belongs to one live item of a brand. A deleted item frees its barcode.
ALTER TABLE catalog.items ADD COLUMN barcode text;
CREATE UNIQUE INDEX items_brand_barcode_uniq ON catalog.items (brand_id, barcode) WHERE barcode IS NOT NULL AND is_active;

-- sellable module, so the plan builder can suggest a price for it
INSERT INTO crm.module_prices (module) VALUES ('barcode_scan') ON CONFLICT DO NOTHING;
