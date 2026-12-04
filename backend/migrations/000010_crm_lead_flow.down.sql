DROP TABLE IF EXISTS crm.lead_owner_history;
DROP TABLE IF EXISTS crm.lead_activities;
DROP INDEX IF EXISTS crm.leads_owner_idx;
DROP INDEX IF EXISTS crm.leads_source_idx;
DROP INDEX IF EXISTS crm.leads_phone_norm_idx;
ALTER TABLE crm.leads
  DROP COLUMN IF EXISTS deleted_by, DROP COLUMN IF EXISTS deleted_at, DROP COLUMN IF EXISTS last_enquiry_at,
  DROP COLUMN IF EXISTS reenquiry_count, DROP COLUMN IF EXISTS lost_reason, DROP COLUMN IF EXISTS is_hot,
  DROP COLUMN IF EXISTS utm_campaign, DROP COLUMN IF EXISTS utm_medium, DROP COLUMN IF EXISTS utm_source,
  DROP COLUMN IF EXISTS source, DROP COLUMN IF EXISTS phone_norm;
UPDATE crm.leads SET stage = CASE stage
  WHEN 'contacted' THEN 'new' WHEN 'demo_done' THEN 'demo' WHEN 'trial_expired' THEN 'trial' WHEN 'not_renewed' THEN 'paid'
  ELSE stage END;
ALTER TABLE crm.leads DROP CONSTRAINT leads_stage_check;
ALTER TABLE crm.leads ADD CONSTRAINT leads_stage_check CHECK (stage IN ('new','demo','trial','paid','lost'));
DROP FUNCTION IF EXISTS crm.norm_phone(text);
