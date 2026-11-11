-- =====================================================================
-- 000004 FIXED ROLES: the same 5 roles for every restaurant. Owners cannot edit them.
--   owner, manager -> Admin app          cashier -> POS     waiter -> Waiter     kitchen -> Kitchen
-- =====================================================================

-- new permissions; role.manage and pos.use no longer exist
INSERT INTO permissions (code, description) VALUES
 ('shift.manage', 'Open and close cash shifts'),
 ('hr.manage',    'Manage employees and attendance')
ON CONFLICT (code) DO NOTHING;

-- point every user at the single global role, then drop all per-brand role copies and custom roles
UPDATE users u SET role_id = g.id
FROM roles r JOIN roles g ON g.brand_id IS NULL AND g.code = r.code
WHERE u.role_id = r.id AND r.brand_id IS NOT NULL;

DELETE FROM roles WHERE brand_id IS NOT NULL;
ALTER TABLE roles ADD CONSTRAINT roles_fixed_global_only CHECK (brand_id IS NULL);

-- the one and only permission matrix
DELETE FROM role_permissions;
DELETE FROM permissions WHERE code IN ('role.manage', 'pos.use');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON
 (r.code = 'owner'   AND p.code <> ALL (ARRAY['panel.pos','panel.waiter','panel.kitchen','order.create','kitchen.view','bill.generate','shift.manage']))
 OR (r.code = 'manager' AND p.code = ANY (ARRAY['panel.admin','order.void','discount.apply','bill.reprint','qr.approve',
        'table.view','table.manage','menu.manage','staff.manage','report.view','inventory.manage','expense.manage','hr.manage']))
 OR (r.code = 'cashier' AND p.code = ANY (ARRAY['panel.pos','order.create','discount.apply','bill.generate','bill.reprint',
        'shift.manage','qr.approve','table.view']))
 OR (r.code = 'waiter'  AND p.code = ANY (ARRAY['panel.waiter','order.create','qr.approve','table.view']))
 OR (r.code = 'kitchen' AND p.code = ANY (ARRAY['panel.kitchen','kitchen.view']))
WHERE r.brand_id IS NULL;

-- refresh tokens remember which app they were issued for (admin app and POS app are separate logins)
ALTER TABLE refresh_tokens ADD COLUMN app text;
