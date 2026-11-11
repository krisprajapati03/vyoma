ALTER TABLE orders DROP COLUMN IF EXISTS cancel_reason;
ALTER TABLE orders DROP COLUMN IF EXISTS cancelled_by;
ALTER TABLE kots   DROP COLUMN IF EXISTS cancel_reason;
ALTER TABLE kots   DROP COLUMN IF EXISTS cancelled_at;
ALTER TABLE kots   DROP COLUMN IF EXISTS cancelled_by;
DELETE FROM permissions WHERE code = 'order.cancel';
