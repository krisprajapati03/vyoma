DROP TABLE IF EXISTS outlet_allowed_ips;
ALTER TABLE outlets DROP COLUMN IF EXISTS ip_lock;
