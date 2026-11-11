DROP INDEX IF EXISTS uq_roles_brand_code;
DELETE FROM permissions WHERE code IN ('panel.admin','panel.pos','panel.waiter','panel.kitchen','role.manage','table.view');
