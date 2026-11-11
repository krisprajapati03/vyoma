DROP TABLE IF EXISTS audit_logs, refresh_tokens, user_outlets, users, role_permissions, roles, permissions,
  crm_audit_logs, subscriptions, outlets, brands, plans, leads, crm_users CASCADE;
DROP FUNCTION IF EXISTS set_updated_at();
