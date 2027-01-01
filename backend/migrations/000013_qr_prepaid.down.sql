DROP TABLE IF EXISTS notify.push_identity;
DROP TABLE IF EXISTS notify.push_subscriptions;
DROP INDEX IF EXISTS pos.kots_device_idx;
DROP TABLE IF EXISTS qr.checkouts;
DROP TABLE IF EXISTS core.payment_gateways;
ALTER TABLE core.outlets DROP COLUMN IF EXISTS qr_pay_first, DROP COLUMN IF EXISTS qr_accent;
