-- =====================================================================
-- 000001 CORE: CRM staff, plans, brands, outlets, subscriptions, users, RBAC
-- Money is always stored as integer paise (bigint). IDs are UUIDs.
-- =====================================================================

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN NEW.updated_at = now(); RETURN NEW; END;
$$ LANGUAGE plpgsql;

-- ---------------------------------------------------------------------
-- CRM side (your company: sales, support, finance)
-- ---------------------------------------------------------------------
CREATE TABLE crm_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL,
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('super_admin','sales','support','finance')),
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE leads (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    business_name text NOT NULL,
    contact_name text NOT NULL,
    phone        text NOT NULL,
    email        text,
    city         text,
    stage        text NOT NULL DEFAULT 'new' CHECK (stage IN ('new','demo','trial','paid','lost')),
    notes        text,
    owner_id     uuid REFERENCES crm_users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plans (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code          text NOT NULL UNIQUE,
    name          text NOT NULL,
    price_monthly bigint NOT NULL DEFAULT 0,  -- paise
    price_yearly  bigint NOT NULL DEFAULT 0,  -- paise
    max_outlets   int NOT NULL DEFAULT 1,
    max_users     int NOT NULL DEFAULT 5,
    features      jsonb NOT NULL DEFAULT '{}'::jsonb,   -- e.g. {"qr_ordering":true,"inventory":false}
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------
-- Tenancy: Brand -> Outlets (single outlet = brand with one outlet)
-- ---------------------------------------------------------------------
CREATE TABLE brands (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    legal_name text,
    owner_name text,
    phone      text,
    email      text,
    lead_id    uuid REFERENCES leads(id),
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE outlets (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id    uuid NOT NULL REFERENCES brands(id) ON DELETE RESTRICT,
    code        text NOT NULL,                     -- short code used in invoice no, e.g. OUT1
    name        text NOT NULL,
    address     text,
    city        text,
    state_code  text,                              -- GST state code, e.g. 27
    phone       text,
    gstin       text,
    fssai       text,
    upi_id      text,                              -- restaurant UPI VPA for bill QR
    -- GST settings (bill-level tax, not per item)
    tax_mode    text NOT NULL DEFAULT 'regular_gst' CHECK (tax_mode IN ('regular_gst','composition','no_tax')),
    gst_rate_bp int  NOT NULL DEFAULT 500 CHECK (gst_rate_bp BETWEEN 0 AND 2800), -- basis points: 500 = 5%
    price_mode  text NOT NULL DEFAULT 'exclusive' CHECK (price_mode IN ('exclusive','inclusive')),
    service_charge_bp int NOT NULL DEFAULT 0 CHECK (service_charge_bp BETWEEN 0 AND 2000),
    -- QR ordering settings
    qr_enabled      boolean NOT NULL DEFAULT false,
    qr_auto_accept  boolean NOT NULL DEFAULT false,
    qr_require_otp  boolean NOT NULL DEFAULT false,
    status      text NOT NULL DEFAULT 'trial' CHECK (status IN ('trial','active','suspended','closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (brand_id, code)
);
CREATE INDEX idx_outlets_brand ON outlets(brand_id);

CREATE TABLE subscriptions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id    uuid NOT NULL REFERENCES brands(id),
    plan_id     uuid NOT NULL REFERENCES plans(id),
    status      text NOT NULL DEFAULT 'trial' CHECK (status IN ('trial','active','past_due','cancelled','expired')),
    billing_cycle text NOT NULL DEFAULT 'monthly' CHECK (billing_cycle IN ('monthly','yearly')),
    starts_at   timestamptz NOT NULL DEFAULT now(),
    ends_at     timestamptz NOT NULL,
    created_by  uuid REFERENCES crm_users(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_subscriptions_brand ON subscriptions(brand_id);

CREATE TABLE crm_audit_logs (
    id         bigserial PRIMARY KEY,
    crm_user_id uuid REFERENCES crm_users(id),
    action     text NOT NULL,
    entity     text,
    entity_id  text,
    meta       jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------
-- POS users and permission-based RBAC
-- ---------------------------------------------------------------------
CREATE TABLE permissions (
    code        text PRIMARY KEY,                  -- e.g. 'order.void'
    description text NOT NULL
);

CREATE TABLE roles (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id  uuid REFERENCES brands(id) ON DELETE CASCADE,   -- NULL = system default role
    code      text NOT NULL,                       -- owner, manager, cashier, waiter, kitchen, custom
    name      text NOT NULL,
    is_system boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (brand_id, code)
);

CREATE TABLE role_permissions (
    role_id         uuid NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_code text NOT NULL REFERENCES permissions(code) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_code)
);

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id      uuid NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    name          text NOT NULL,
    email         text,
    phone         text,
    password_hash text,                            -- owner/manager login
    pin_hash      text,                            -- staff quick login (4-6 digits)
    role_id       uuid NOT NULL REFERENCES roles(id),
    is_active     boolean NOT NULL DEFAULT true,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_users_email ON users (lower(email)) WHERE email IS NOT NULL;
CREATE INDEX idx_users_brand ON users(brand_id);

-- which outlets a user may work in (brand owner can access all; see app logic)
CREATE TABLE user_outlets (
    user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    outlet_id uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, outlet_id)
);

CREATE TABLE refresh_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_type text NOT NULL CHECK (subject_type IN ('user','crm_user')),
    subject_id uuid NOT NULL,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_logs (
    id         bigserial PRIMARY KEY,
    brand_id   uuid,
    outlet_id  uuid,
    user_id    uuid,
    action     text NOT NULL,                      -- order.void, discount.apply, bill.reprint ...
    entity     text,
    entity_id  text,
    meta       jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_outlet_time ON audit_logs(outlet_id, created_at DESC);

-- updated_at triggers
CREATE TRIGGER trg_crm_users_u BEFORE UPDATE ON crm_users FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_leads_u     BEFORE UPDATE ON leads     FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_plans_u     BEFORE UPDATE ON plans     FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_brands_u    BEFORE UPDATE ON brands    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_outlets_u   BEFORE UPDATE ON outlets   FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_subs_u      BEFORE UPDATE ON subscriptions FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_users_u     BEFORE UPDATE ON users     FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------
-- Seed: permissions
-- ---------------------------------------------------------------------
INSERT INTO permissions (code, description) VALUES
 ('pos.use',            'Use the POS screen'),
 ('order.create',       'Create and edit orders'),
 ('order.void',         'Void or cancel items / orders'),
 ('discount.apply',     'Apply discounts'),
 ('bill.generate',      'Generate bills and take payment'),
 ('bill.reprint',       'Reprint a bill'),
 ('kitchen.view',       'See and update kitchen tickets'),
 ('table.manage',       'Manage tables and areas'),
 ('menu.manage',        'Manage categories and items'),
 ('qr.approve',         'Approve QR table sessions and orders'),
 ('report.view',        'View reports'),
 ('staff.manage',       'Manage users and roles'),
 ('inventory.manage',   'Manage inventory and stock'),
 ('expense.manage',     'Manage expenses'),
 ('salary.manage',      'Manage staff salary'),
 ('settings.manage',    'Change outlet settings');

-- Seed: system roles (brand_id NULL = templates copied per brand at onboarding)
INSERT INTO roles (brand_id, code, name, is_system) VALUES
 (NULL,'owner','Owner',true),
 (NULL,'manager','Manager',true),
 (NULL,'cashier','Cashier',true),
 (NULL,'waiter','Waiter',true),
 (NULL,'kitchen','Kitchen',true);

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r CROSS JOIN permissions p
WHERE r.brand_id IS NULL AND r.code = 'owner';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN
 ('pos.use','order.create','order.void','discount.apply','bill.generate','bill.reprint','kitchen.view',
  'table.manage','menu.manage','qr.approve','report.view','staff.manage','inventory.manage','expense.manage','salary.manage')
WHERE r.brand_id IS NULL AND r.code = 'manager';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN
 ('pos.use','order.create','bill.generate','qr.approve','table.manage')
WHERE r.brand_id IS NULL AND r.code = 'cashier';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('order.create','qr.approve')
WHERE r.brand_id IS NULL AND r.code = 'waiter';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN ('kitchen.view')
WHERE r.brand_id IS NULL AND r.code = 'kitchen';

-- Seed: starter plans
INSERT INTO plans (code, name, price_monthly, price_yearly, max_outlets, max_users, features) VALUES
 ('starter','Starter',49900,499000,1,5,'{"qr_ordering":false,"inventory":false}'),
 ('growth','Growth',99900,999000,3,15,'{"qr_ordering":true,"inventory":true}'),
 ('franchise','Franchise',249900,2499000,25,100,'{"qr_ordering":true,"inventory":true,"multi_outlet":true}');
