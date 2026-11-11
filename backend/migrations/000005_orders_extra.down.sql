ALTER TABLE device_sessions DROP COLUMN IF EXISTS is_owner;
ALTER TABLE table_sessions DROP COLUMN IF EXISTS guest_name;
DROP TABLE IF EXISTS notification_reads, notifications;
ALTER TABLE kots DROP COLUMN IF EXISTS ready_at, DROP COLUMN IF EXISTS served_at, DROP COLUMN IF EXISTS device_session_id, DROP COLUMN IF EXISTS source;
ALTER TABLE orders DROP COLUMN IF EXISTS closed_at, DROP COLUMN IF EXISTS bill_requested_at;
DROP INDEX IF EXISTS uq_shift_open_per_user;
ALTER TABLE payments DROP COLUMN IF EXISTS shift_id;
