-- Cashier may cancel a KOT or a whole unpaid order. The cancel is printed on a slip and saved here:
-- who cancelled, when and why (kept forever, also visible in reports and the audit trail).

INSERT INTO permissions (code, description) VALUES
 ('order.cancel', 'Cancel a KOT or a whole order (a cancel slip is printed)');

-- roles are fixed for every restaurant: owner, manager and cashier get it; waiter and kitchen do not
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'order.cancel' FROM roles r WHERE r.brand_id IS NULL AND r.code IN ('owner', 'manager', 'cashier');

ALTER TABLE kots   ADD COLUMN cancelled_by  uuid REFERENCES users(id);
ALTER TABLE kots   ADD COLUMN cancelled_at  timestamptz;
ALTER TABLE kots   ADD COLUMN cancel_reason text;

ALTER TABLE orders ADD COLUMN cancelled_by  uuid REFERENCES users(id);
ALTER TABLE orders ADD COLUMN cancel_reason text;

-- orders and KOTs cancelled before this migration: keep what we know
UPDATE kots SET cancelled_at = updated_at WHERE status = 'cancelled' AND cancelled_at IS NULL;
