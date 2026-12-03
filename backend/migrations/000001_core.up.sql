-- =====================================================================
-- 000001 CORE schema: restaurants (brands, outlets), staff logins, roles and permissions.
--
-- The database is split into one schema per module, nothing lives in "public":
--   core       brands, outlets, users, roles, permissions, login tokens, audit trail   (this file)
--   crm        our own sales / billing / support side                                  (000002)
--   catalog    menu, add-ons, areas, tables                                            (000003)
--   pos        orders, KOT, bills, payments, shifts                                    (000004)
--   qr         guest QR sessions                                                       (000005)
--   notify     in-app notifications                                                    (000005)
--   inventory  stock, suppliers, purchases, recipes                                    (000006)
--   finance    expenses                                                                (000007)
--   hr         employees, attendance, advances, payroll                                (000007)
--   loyalty    customers and points                                                    (000008)
--
-- Every id is a bigint identity (1, 2, 3 ...). Money is bigint paise.
-- Public links never use an id: they carry a long random token (qr_token, share_token).
-- =====================================================================

CREATE SCHEMA IF NOT EXISTS core;
CREATE SCHEMA IF NOT EXISTS crm;
CREATE SCHEMA IF NOT EXISTS catalog;
CREATE SCHEMA IF NOT EXISTS pos;
CREATE SCHEMA IF NOT EXISTS qr;
CREATE SCHEMA IF NOT EXISTS notify;
CREATE SCHEMA IF NOT EXISTS inventory;
CREATE SCHEMA IF NOT EXISTS finance;
CREATE SCHEMA IF NOT EXISTS hr;
CREATE SCHEMA IF NOT EXISTS loyalty;

CREATE FUNCTION core.set_updated_at() RETURNS trigger AS $$
BEGIN NEW.updated_at = now(); RETURN NEW; END;
$$ LANGUAGE plpgsql;

-- ---------------------------------------------------------------------
-- Restaurants: Brand -> Outlets (a single restaurant = a brand with one outlet)
-- brands.lead_id points at crm.leads; that foreign key is added in 000002.
-- ---------------------------------------------------------------------
CREATE TABLE core.brands (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL,
    legal_name text,
    owner_name text,
    phone      text,
    email      text,
    lead_id    bigint,
    is_active  boolean NOT NULL DEFAULT true,
    -- shows the quick "Cancel order" button on the POS table card
    quick_cancel boolean NOT NULL DEFAULT false,
    -- loyalty settings: earn = points per 100 rupees paid, point_value = paise of discount one point is worth
    loyalty_enabled       boolean NOT NULL DEFAULT false,
    loyalty_earn_per_100  int     NOT NULL DEFAULT 5    CHECK (loyalty_earn_per_100 BETWEEN 0 AND 1000),
    loyalty_point_value   int     NOT NULL DEFAULT 100  CHECK (loyalty_point_value BETWEEN 1 AND 100000),
    loyalty_min_redeem    int     NOT NULL DEFAULT 50   CHECK (loyalty_min_redeem >= 0),
    loyalty_max_redeem_bp int     NOT NULL DEFAULT 5000 CHECK (loyalty_max_redeem_bp BETWEEN 0 AND 10000),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.outlets (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id    bigint NOT NULL REFERENCES core.brands(id) ON DELETE RESTRICT,
    code        text NOT NULL,                     -- short code used in the invoice number, e.g. OUT1
    name        text NOT NULL,
    address     text,
    city        text,
    state_code  text,                              -- GST state code, e.g. 27
    phone       text,
    gstin       text,
    fssai       text,
    upi_id      text,                              -- restaurant UPI id for the bill QR
    -- GST settings (tax is charged on the bill, never per item)
    tax_mode    text NOT NULL DEFAULT 'regular_gst' CHECK (tax_mode IN ('regular_gst','composition','no_tax')),
    gst_rate_bp int  NOT NULL DEFAULT 500 CHECK (gst_rate_bp BETWEEN 0 AND 2800),   -- basis points: 500 = 5%
    price_mode  text NOT NULL DEFAULT 'exclusive' CHECK (price_mode IN ('exclusive','inclusive')),
    service_charge_bp int NOT NULL DEFAULT 0 CHECK (service_charge_bp BETWEEN 0 AND 2000),
    -- QR ordering
    qr_enabled      boolean NOT NULL DEFAULT false,
    qr_auto_accept  boolean NOT NULL DEFAULT false,
    qr_require_otp  boolean NOT NULL DEFAULT false,
    -- takeaway: false = KOT to the kitchen first; true = direct billing, no KOT
    takeaway_direct boolean NOT NULL DEFAULT false,
    -- when on, POS staff can work only from the public IPs listed in core.outlet_allowed_ips
    ip_lock         boolean NOT NULL DEFAULT false,
    -- discount limit per role, basis points of the bill subtotal (10000 = no limit); the owner is never limited
    cashier_max_discount_bp int NOT NULL DEFAULT 10000 CHECK (cashier_max_discount_bp BETWEEN 0 AND 10000),
    manager_max_discount_bp int NOT NULL DEFAULT 10000 CHECK (manager_max_discount_bp BETWEEN 0 AND 10000),
    status      text NOT NULL DEFAULT 'trial' CHECK (status IN ('trial','active','suspended','closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (brand_id, code)
);
CREATE INDEX outlets_brand_idx ON core.outlets(brand_id);

-- ---------------------------------------------------------------------
-- Roles and permissions: the SAME five roles for every restaurant, owners cannot edit them.
--   owner, manager -> Admin app     cashier -> POS     waiter -> Waiter     kitchen -> Kitchen
-- ---------------------------------------------------------------------
CREATE TABLE core.permissions (
    code        text PRIMARY KEY,                  -- e.g. 'order.void'
    description text NOT NULL
);

CREATE TABLE core.roles (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code      text NOT NULL UNIQUE,                -- owner, manager, cashier, waiter, kitchen
    name      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.role_permissions (
    role_id         bigint NOT NULL REFERENCES core.roles(id) ON DELETE CASCADE,
    permission_code text   NOT NULL REFERENCES core.permissions(code) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_code)
);

CREATE TABLE core.users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id      bigint NOT NULL REFERENCES core.brands(id) ON DELETE CASCADE,
    name          text NOT NULL,
    email         text,
    phone         text,
    password_hash text,                            -- owner / manager login
    pin_hash      text,                            -- staff quick login (4-6 digits)
    role_id       bigint NOT NULL REFERENCES core.roles(id),
    is_active     boolean NOT NULL DEFAULT true,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_uq ON core.users (lower(email)) WHERE email IS NOT NULL;
CREATE INDEX users_brand_idx ON core.users(brand_id);

-- which outlets a user may work in
CREATE TABLE core.user_outlets (
    user_id   bigint NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    outlet_id bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, outlet_id)
);

-- Optional per-outlet network lock (outlets.ip_lock): POS-app staff can sign in and work only from these
-- public IPs. Owner / manager (Admin app) are never blocked, so they can always fix the list.
CREATE TABLE core.outlet_allowed_ips (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    cidr       cidr   NOT NULL,                    -- a single IP is stored as /32 (IPv6: /128)
    label      text,
    created_by bigint REFERENCES core.users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, cidr)
);
CREATE INDEX outlet_allowed_ips_outlet_idx ON core.outlet_allowed_ips (outlet_id);

-- subject_type says which table subject_id belongs to: core.users or crm.users
CREATE TABLE core.refresh_tokens (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    subject_type text   NOT NULL CHECK (subject_type IN ('user','crm_user')),
    subject_id   bigint NOT NULL,
    app          text,                             -- which app the token was issued for (admin / pos / crm)
    token_hash   text   NOT NULL UNIQUE,
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX refresh_tokens_subject_idx ON core.refresh_tokens(subject_type, subject_id);

CREATE TABLE core.audit_logs (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id   bigint,
    outlet_id  bigint,
    user_id    bigint,
    action     text NOT NULL,                      -- order.void, discount.apply, bill.reprint ...
    entity     text,
    entity_id  text,
    meta       jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_outlet_time_idx ON core.audit_logs(outlet_id, created_at DESC);

CREATE TRIGGER brands_updated  BEFORE UPDATE ON core.brands  FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER outlets_updated BEFORE UPDATE ON core.outlets FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER users_updated   BEFORE UPDATE ON core.users   FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();

-- ---------------------------------------------------------------------
-- The one and only permission matrix
-- ---------------------------------------------------------------------
INSERT INTO core.permissions (code, description) VALUES
 ('panel.admin',      'Open the Admin panel (setup, staff, reports)'),
 ('panel.pos',        'Open the POS / cashier panel'),
 ('panel.waiter',     'Open the Waiter panel'),
 ('panel.kitchen',    'Open the Kitchen panel'),
 ('order.create',     'Create and edit orders'),
 ('order.void',       'Void or cancel items / orders'),
 ('order.cancel',     'Cancel a KOT or a whole order (a cancel slip is printed)'),
 ('discount.apply',   'Apply discounts'),
 ('bill.generate',    'Generate bills and take payment'),
 ('bill.reprint',     'Reprint a bill'),
 ('shift.manage',     'Open and close cash shifts'),
 ('kitchen.view',     'See and update kitchen tickets'),
 ('table.view',       'See the table list when taking orders'),
 ('table.manage',     'Manage tables and areas'),
 ('menu.manage',      'Manage categories and items'),
 ('qr.approve',       'Approve QR table sessions and orders'),
 ('report.view',      'View reports'),
 ('staff.manage',     'Manage users'),
 ('inventory.manage', 'Manage inventory and stock'),
 ('expense.manage',   'Manage expenses'),
 ('salary.manage',    'Manage staff salary'),
 ('hr.manage',        'Manage employees and attendance'),
 ('settings.manage',  'Change outlet settings'),
 ('customer.manage',  'Customers and loyalty points: look up, attach to a bill, redeem points');

INSERT INTO core.roles (code, name) VALUES
 ('owner','Owner'), ('manager','Manager'), ('cashier','Cashier'), ('waiter','Waiter'), ('kitchen','Kitchen');

INSERT INTO core.role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
 ('owner','panel.admin'),('owner','order.void'),('owner','order.cancel'),('owner','discount.apply'),
 ('owner','bill.reprint'),('owner','qr.approve'),('owner','report.view'),('owner','table.view'),
 ('owner','table.manage'),('owner','menu.manage'),('owner','staff.manage'),('owner','inventory.manage'),
 ('owner','expense.manage'),('owner','salary.manage'),('owner','hr.manage'),('owner','settings.manage'),
 ('owner','customer.manage'),

 ('manager','panel.admin'),('manager','order.void'),('manager','order.cancel'),('manager','discount.apply'),
 ('manager','bill.reprint'),('manager','qr.approve'),('manager','report.view'),('manager','table.view'),
 ('manager','table.manage'),('manager','menu.manage'),('manager','staff.manage'),('manager','inventory.manage'),
 ('manager','expense.manage'),('manager','hr.manage'),('manager','customer.manage'),

 ('cashier','panel.pos'),('cashier','order.create'),('cashier','order.cancel'),('cashier','discount.apply'),
 ('cashier','bill.generate'),('cashier','bill.reprint'),('cashier','shift.manage'),('cashier','qr.approve'),
 ('cashier','table.view'),('cashier','customer.manage'),

 ('waiter','panel.waiter'),('waiter','order.create'),('waiter','qr.approve'),('waiter','table.view'),

 ('kitchen','panel.kitchen'),('kitchen','kitchen.view')
) AS m(role_code, perm_code)
JOIN core.roles r ON r.code = m.role_code
JOIN core.permissions p ON p.code = m.perm_code;
