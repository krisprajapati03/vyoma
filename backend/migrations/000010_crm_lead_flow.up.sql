-- CRM lead flow: call/follow-up log, duplicate-safe phone, lead source, richer stages, owner history, soft delete.

-- one place that decides what "the same phone number" means: digits only, India without 91 / leading 0
CREATE FUNCTION crm.norm_phone(p text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE
           WHEN d ~ '^91[0-9]{10}$' THEN substr(d, 3)
           WHEN d ~ '^0[0-9]{10}$' THEN substr(d, 2)
           ELSE d
         END
  FROM (SELECT regexp_replace(regexp_replace(coalesce(p, ''), '[^0-9]', '', 'g'), '^00', '') AS d) x
$$;

ALTER TABLE crm.leads DROP CONSTRAINT leads_stage_check;
ALTER TABLE crm.leads ADD CONSTRAINT leads_stage_check CHECK (stage IN
  ('new','contacted','demo','demo_done','trial','trial_expired','paid','not_renewed','lost'));

ALTER TABLE crm.leads
  ADD COLUMN phone_norm       text GENERATED ALWAYS AS (crm.norm_phone(phone)) STORED,
  ADD COLUMN source           text NOT NULL DEFAULT 'manual',
  ADD COLUMN utm_source       text,
  ADD COLUMN utm_medium       text,
  ADD COLUMN utm_campaign     text,
  ADD COLUMN is_hot           boolean NOT NULL DEFAULT false,
  ADD COLUMN lost_reason      text,
  ADD COLUMN reenquiry_count  int NOT NULL DEFAULT 0,
  ADD COLUMN last_enquiry_at  timestamptz,
  ADD COLUMN deleted_at       timestamptz,
  ADD COLUMN deleted_by       bigint REFERENCES crm.users(id);

-- not UNIQUE on purpose: old data may already hold duplicates. The app serialises creates per phone instead.
CREATE INDEX leads_phone_norm_idx ON crm.leads(phone_norm) WHERE deleted_at IS NULL;
CREATE INDEX leads_source_idx     ON crm.leads(source, created_at) WHERE deleted_at IS NULL;
CREATE INDEX leads_owner_idx      ON crm.leads(owner_id) WHERE deleted_at IS NULL;

-- every call / follow-up / demo / WhatsApp on a lead, with an optional reminder
CREATE TABLE crm.lead_activities (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lead_id      bigint NOT NULL REFERENCES crm.leads(id),
    user_id      bigint REFERENCES crm.users(id),
    kind         text NOT NULL CHECK (kind IN ('call','follow_up','demo','whatsapp','meeting')),
    outcome      text NOT NULL DEFAULT '' CHECK (outcome IN
                   ('','connected','not_picked','busy','switched_off','wrong_number','callback','interested','not_interested','demo_booked')),
    notes        text NOT NULL DEFAULT '',
    duration_sec int NOT NULL DEFAULT 0 CHECK (duration_sec >= 0),
    remind_at    timestamptz,
    remind_done  boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lead_activities_lead_idx ON crm.lead_activities(lead_id, created_at DESC);
CREATE INDEX lead_activities_user_idx ON crm.lead_activities(user_id, created_at);
CREATE INDEX lead_activities_due_idx  ON crm.lead_activities(remind_at) WHERE remind_at IS NOT NULL AND NOT remind_done;

-- who owned a lead and when it changed hands
CREATE TABLE crm.lead_owner_history (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lead_id    bigint NOT NULL REFERENCES crm.leads(id),
    from_user  bigint REFERENCES crm.users(id),
    to_user    bigint REFERENCES crm.users(id),
    changed_by bigint REFERENCES crm.users(id),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lead_owner_history_lead_idx ON crm.lead_owner_history(lead_id, created_at DESC);
CREATE INDEX lead_owner_history_to_idx   ON crm.lead_owner_history(to_user, created_at);
