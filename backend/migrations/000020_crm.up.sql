-- =====================================================================
-- 000020 CRM: lead notes, invoices, payments, support tickets
-- Money is integer paise. Our own company invoices restaurants for the SaaS fee.
-- =====================================================================

CREATE TABLE crm_lead_notes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id    uuid NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
    author_id  uuid REFERENCES crm_users(id),
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_crm_lead_notes_lead ON crm_lead_notes(lead_id, created_at DESC);

-- invoice numbers: CRM/25-26/0001, one counter per financial year (April to March)
CREATE TABLE crm_invoice_seq (
    fy   text PRIMARY KEY,
    last int NOT NULL DEFAULT 0
);

CREATE TABLE crm_invoices (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_no      text NOT NULL UNIQUE,
    brand_id        uuid NOT NULL REFERENCES brands(id),
    subscription_id uuid REFERENCES subscriptions(id),
    description     text NOT NULL DEFAULT '',
    subtotal        bigint NOT NULL CHECK (subtotal >= 0),
    tax_bp          int NOT NULL DEFAULT 1800,
    tax_amount      bigint NOT NULL CHECK (tax_amount >= 0),
    total           bigint NOT NULL CHECK (total >= 0),
    status          text NOT NULL DEFAULT 'unpaid' CHECK (status IN ('unpaid','paid','void')),
    period_applied  boolean NOT NULL DEFAULT false,   -- true once the paid period was added to the subscription
    issued_on       date NOT NULL DEFAULT ((now() AT TIME ZONE 'Asia/Kolkata')::date),
    due_on          date NOT NULL DEFAULT (((now() AT TIME ZONE 'Asia/Kolkata')::date) + 7),
    paid_at         timestamptz,
    created_by      uuid REFERENCES crm_users(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_crm_invoices_brand ON crm_invoices(brand_id);
CREATE INDEX idx_crm_invoices_status ON crm_invoices(status, issued_on DESC);

CREATE TABLE crm_invoice_lines (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id  uuid NOT NULL REFERENCES crm_invoices(id) ON DELETE CASCADE,
    position    int NOT NULL DEFAULT 0,
    description text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('fee','tax')),
    amount      bigint NOT NULL CHECK (amount >= 0)
);
CREATE INDEX idx_crm_invoice_lines_inv ON crm_invoice_lines(invoice_id, position);

CREATE TABLE crm_payments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id  uuid NOT NULL REFERENCES crm_invoices(id),
    amount      bigint NOT NULL CHECK (amount > 0),
    method      text NOT NULL CHECK (method IN ('upi','bank','cash','cheque')),
    reference   text NOT NULL DEFAULT '',
    paid_on     date NOT NULL DEFAULT ((now() AT TIME ZONE 'Asia/Kolkata')::date),
    received_by uuid REFERENCES crm_users(id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_crm_payments_invoice ON crm_payments(invoice_id);

CREATE TABLE crm_tickets (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_no   bigint GENERATED ALWAYS AS IDENTITY,
    brand_id    uuid REFERENCES brands(id),
    outlet_id   uuid REFERENCES outlets(id),
    subject     text NOT NULL,
    description text NOT NULL DEFAULT '',
    priority    text NOT NULL DEFAULT 'medium' CHECK (priority IN ('low','medium','high','urgent')),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','resolved','closed')),
    assigned_to uuid REFERENCES crm_users(id),
    created_by  uuid REFERENCES crm_users(id),
    resolved_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_crm_tickets_status ON crm_tickets(status, created_at DESC);
CREATE INDEX idx_crm_tickets_brand ON crm_tickets(brand_id);

CREATE TABLE crm_ticket_comments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id  uuid NOT NULL REFERENCES crm_tickets(id) ON DELETE CASCADE,
    author_id  uuid REFERENCES crm_users(id),
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_crm_ticket_comments ON crm_ticket_comments(ticket_id, created_at);

CREATE INDEX idx_crm_audit_time ON crm_audit_logs(created_at DESC);

CREATE TRIGGER trg_crm_invoices_u BEFORE UPDATE ON crm_invoices FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_crm_tickets_u  BEFORE UPDATE ON crm_tickets  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
