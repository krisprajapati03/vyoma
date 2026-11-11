-- =====================================================================
-- 000003 RBAC: one permission per PANEL so every role only sees its own screens,
-- plus role management and per-outlet staff scoping.
-- =====================================================================

INSERT INTO permissions (code, description) VALUES
 ('panel.admin',   'Open the Admin panel (setup, staff, reports)'),
 ('panel.pos',     'Open the POS / cashier panel'),
 ('panel.waiter',  'Open the Waiter panel'),
 ('panel.kitchen', 'Open the Kitchen panel'),
 ('role.manage',   'Create roles and change role permissions'),
 ('table.view',    'See the table list when taking orders')
ON CONFLICT (code) DO NOTHING;

-- Apply to template roles (brand_id NULL) AND to every brand's copy, matched by role code.
-- owner: admin panel + role management (other panels can be granted later from Roles page)
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('panel.admin','role.manage','table.view')
WHERE r.code = 'owner' ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('panel.admin','table.view')
WHERE r.code = 'manager' ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('panel.pos','table.view')
WHERE r.code = 'cashier' ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('panel.waiter','table.view')
WHERE r.code = 'waiter' ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('panel.kitchen')
WHERE r.code = 'kitchen' ON CONFLICT DO NOTHING;

-- A waiter takes orders but must not see bills or discounts; a cashier does not manage tables/menu.
DELETE FROM role_permissions WHERE permission_code IN ('table.manage')
  AND role_id IN (SELECT id FROM roles WHERE code IN ('cashier','waiter'));

-- Role codes inside one brand must be unique (custom roles get generated codes)
CREATE UNIQUE INDEX IF NOT EXISTS uq_roles_brand_code ON roles(brand_id, code) WHERE brand_id IS NOT NULL;
