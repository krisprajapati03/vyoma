ALTER TABLE order_items DROP COLUMN IF EXISTS added_by;
DROP INDEX IF EXISTS idx_device_sessions_session;
ALTER TABLE device_sessions DROP COLUMN IF EXISTS guest_name, DROP COLUMN IF EXISTS locked_until, DROP COLUMN IF EXISTS failed_attempts;
DROP INDEX IF EXISTS uq_bill_order_active;
DROP TABLE IF EXISTS kot_counters, order_counters;
