DELETE FROM crm.module_prices WHERE module = 'barcode_scan';
DROP INDEX IF EXISTS catalog.items_brand_barcode_uniq;
ALTER TABLE catalog.items DROP COLUMN IF EXISTS barcode;
ALTER TABLE core.brands DROP COLUMN IF EXISTS business_type;
