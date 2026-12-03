-- =====================================================================
-- 000002 CRM schema: our own company. Leads, plans, subscriptions, invoices, support tickets.
-- Money is bigint paise. We invoice restaurants for the SaaS fee.
-- =====================================================================

CREATE TABLE crm.users (                          -- our sales / support / finance team
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          text NOT NULL,
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('super_admin','sales','support','finance')),
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE crm.leads (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    business_name text NOT NULL,
    contact_name  text NOT NULL,
    phone         text NOT NULL,
    email         text,
    city          text,
    stage         text NOT NULL DEFAULT 'new' CHECK (stage IN ('new','demo','trial','paid','lost')),
    notes         text,
    owner_id      bigint REFERENCES crm.users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE crm.lead_notes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lead_id    bigint NOT NULL REFERENCES crm.leads(id) ON DELETE CASCADE,
    author_id  bigint REFERENCES crm.users(id),
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lead_notes_lead_idx ON crm.lead_notes(lead_id, created_at DESC);

-- a restaurant is created from a lead
ALTER TABLE core.brands ADD CONSTRAINT brands_lead_fk FOREIGN KEY (lead_id) REFERENCES crm.leads(id);

CREATE TABLE crm.plans (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code          text NOT NULL UNIQUE,
    name          text NOT NULL,
    price_monthly bigint NOT NULL DEFAULT 0,       -- paise
    price_yearly  bigint NOT NULL DEFAULT 0,       -- paise
    max_outlets   int NOT NULL DEFAULT 1,
    max_users     int NOT NULL DEFAULT 5,
    -- price of one extra user per cycle, before GST. 0 = this plan does not sell extra users
    extra_user_monthly bigint NOT NULL DEFAULT 0 CHECK (extra_user_monthly >= 0),
    extra_user_yearly  bigint NOT NULL DEFAULT 0 CHECK (extra_user_yearly >= 0),
    features      jsonb NOT NULL DEFAULT '{}'::jsonb,   -- module flags, e.g. {"qr_ordering":true,"inventory":false}
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- Price list for sellable modules. A plan is a bundle of modules; these prices only SUGGEST the plan price.
CREATE TABLE crm.module_prices (
    module        text PRIMARY KEY,
    price_monthly bigint NOT NULL DEFAULT 0 CHECK (price_monthly >= 0),   -- paise, before GST
    price_yearly  bigint NOT NULL DEFAULT 0 CHECK (price_yearly >= 0),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE crm.subscriptions (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id      bigint NOT NULL REFERENCES core.brands(id),
    plan_id       bigint NOT NULL REFERENCES crm.plans(id),
    status        text NOT NULL DEFAULT 'trial' CHECK (status IN ('trial','active','past_due','cancelled','expired')),
    billing_cycle text NOT NULL DEFAULT 'monthly' CHECK (billing_cycle IN ('monthly','yearly')),
    -- users bought on top of the plan: allowed users = plans.max_users + extra_users
    extra_users   int NOT NULL DEFAULT 0 CHECK (extra_users BETWEEN 0 AND 1000),
    starts_at     timestamptz NOT NULL DEFAULT now(),
    ends_at       timestamptz NOT NULL,
    created_by    bigint REFERENCES crm.users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX subscriptions_brand_idx ON crm.subscriptions(brand_id);

-- invoice numbers: CRM/25-26/0001, one counter per financial year (April to March)
CREATE TABLE crm.invoice_seq (
    fy   text PRIMARY KEY,
    last int NOT NULL DEFAULT 0
);

CREATE TABLE crm.invoices (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_no      text NOT NULL UNIQUE,
    brand_id        bigint NOT NULL REFERENCES core.brands(id),
    subscription_id bigint REFERENCES crm.subscriptions(id),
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
    created_by      bigint REFERENCES crm.users(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX invoices_brand_idx  ON crm.invoices(brand_id);
CREATE INDEX invoices_status_idx ON crm.invoices(status, issued_on DESC);

CREATE TABLE crm.invoice_lines (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_id  bigint NOT NULL REFERENCES crm.invoices(id) ON DELETE CASCADE,
    position    int NOT NULL DEFAULT 0,
    description text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('fee','tax')),
    amount      bigint NOT NULL CHECK (amount >= 0)
);
CREATE INDEX invoice_lines_invoice_idx ON crm.invoice_lines(invoice_id, position);

CREATE TABLE crm.payments (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_id  bigint NOT NULL REFERENCES crm.invoices(id),
    amount      bigint NOT NULL CHECK (amount > 0),
    method      text NOT NULL CHECK (method IN ('upi','bank','cash','cheque')),
    reference   text NOT NULL DEFAULT '',
    paid_on     date NOT NULL DEFAULT ((now() AT TIME ZONE 'Asia/Kolkata')::date),
    received_by bigint REFERENCES crm.users(id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_invoice_idx ON crm.payments(invoice_id);

-- the ticket number people quote is the id itself
CREATE TABLE crm.tickets (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id    bigint REFERENCES core.brands(id),
    outlet_id   bigint REFERENCES core.outlets(id),
    subject     text NOT NULL,
    description text NOT NULL DEFAULT '',
    priority    text NOT NULL DEFAULT 'medium' CHECK (priority IN ('low','medium','high','urgent')),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','resolved','closed')),
    assigned_to bigint REFERENCES crm.users(id),
    created_by  bigint REFERENCES crm.users(id),
    resolved_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tickets_status_idx ON crm.tickets(status, created_at DESC);
CREATE INDEX tickets_brand_idx  ON crm.tickets(brand_id);

CREATE TABLE crm.ticket_comments (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id  bigint NOT NULL REFERENCES crm.tickets(id) ON DELETE CASCADE,
    author_id  bigint REFERENCES crm.users(id),
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ticket_comments_ticket_idx ON crm.ticket_comments(ticket_id, created_at);

CREATE TABLE crm.audit_logs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    crm_user_id bigint REFERENCES crm.users(id),
    action      text NOT NULL,
    entity      text,
    entity_id   text,
    meta        jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_time_idx ON crm.audit_logs(created_at DESC);

CREATE TRIGGER users_updated         BEFORE UPDATE ON crm.users         FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER leads_updated         BEFORE UPDATE ON crm.leads         FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER plans_updated         BEFORE UPDATE ON crm.plans         FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER subscriptions_updated BEFORE UPDATE ON crm.subscriptions FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER invoices_updated      BEFORE UPDATE ON crm.invoices      FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER tickets_updated       BEFORE UPDATE ON crm.tickets       FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();

INSERT INTO crm.plans (code, name, price_monthly, price_yearly, max_outlets, max_users, features) VALUES
 ('starter','Starter',49900,499000,1,5,'{"qr_ordering":false,"inventory":false}'),
 ('growth','Growth',99900,999000,3,15,'{"qr_ordering":true,"inventory":true}'),
 ('franchise','Franchise',249900,2499000,25,100,'{"qr_ordering":true,"inventory":true,"multi_outlet":true}');

INSERT INTO crm.module_prices (module) VALUES
 ('core'), ('staff_mgmt'), ('hr'), ('payroll'), ('expenses'), ('inventory'), ('reports'), ('qr_ordering');
