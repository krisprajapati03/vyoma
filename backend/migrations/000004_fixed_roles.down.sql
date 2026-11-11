ALTER TABLE refresh_tokens DROP COLUMN IF EXISTS app;
ALTER TABLE roles DROP CONSTRAINT IF EXISTS roles_fixed_global_only;
DELETE FROM permissions WHERE code IN ('shift.manage', 'hr.manage');
