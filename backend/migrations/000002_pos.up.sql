-- =====================================================================
-- 000002 POS: menu, tables, orders, KOT, bills, payments, shifts, QR sessions
-- Tax is applied at BILL level (outlet gst setting). Items carry price only.
-- =====================================================================

-- ---------------------------------------------------------------------
-- Menu (brand master, outlet can override price / availability)
-- ---------------------------------------------------------------------
CREATE TABLE categories (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id   uuid NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    name       text NOT NULL,
    sort_order int NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_categories_brand ON categories(brand_id);

CREATE TABLE items (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id    uuid NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    category_id uuid NOT NULL REFERENCES categories(id),
    name        text NOT NULL,
    description text,
    food_type   text NOT NULL DEFAULT 'veg' CHECK (food_type IN ('veg','non_veg','egg','none')),
    price       bigint NOT NULL CHECK (price >= 0),        -- paise, base price
    outside_gst boolean NOT NULL DEFAULT false,            -- alcohol / MRP items billed without GST
    image_url   text,
    sort_order  int NOT NULL DEFAULT 0,
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_items_brand_cat ON items(brand_id, category_id);

CREATE TABLE item_variants (                                -- Half / Full, Small / Large
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id    uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    name       text NOT NULL,
    price      bigint NOT NULL CHECK (price >= 0),
    sort_order int NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true
);

CREATE TABLE modifier_groups (                              -- "Extra toppings", "Spice level"
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id  uuid NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    name      text NOT NULL,
    min_select int NOT NULL DEFAULT 0,
    max_select int NOT NULL DEFAULT 1
);
CREATE TABLE modifiers (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id  uuid NOT NULL REFERENCES modifier_groups(id) ON DELETE CASCADE,
    name      text NOT NULL,
    price     bigint NOT NULL DEFAULT 0 CHECK (price >= 0),
    is_active boolean NOT NULL DEFAULT true
);
CREATE TABLE item_modifier_groups (
    item_id  uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES modifier_groups(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, group_id)
);

CREATE TABLE outlet_items (                                 -- per-outlet override
    outlet_id    uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    item_id      uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    price        bigint CHECK (price >= 0),                 -- NULL = use brand price
    is_available boolean NOT NULL DEFAULT true,
    PRIMARY KEY (outlet_id, item_id)
);

-- ---------------------------------------------------------------------
-- Areas and tables
-- ---------------------------------------------------------------------
CREATE TABLE areas (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    name       text NOT NULL,
    sort_order int NOT NULL DEFAULT 0
);

CREATE TABLE dining_tables (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    area_id    uuid REFERENCES areas(id) ON DELETE SET NULL,
    name       text NOT NULL,                               -- "T1", "A-4"
    seats      int NOT NULL DEFAULT 4,
    status     text NOT NULL DEFAULT 'free' CHECK (status IN ('free','occupied','bill_requested','blocked')),
    qr_token   text NOT NULL UNIQUE,                        -- random 32+ chars, regenerate any time
    is_active  boolean NOT NULL DEFAULT true,
    UNIQUE (outlet_id, name)
);

-- ---------------------------------------------------------------------
-- Orders, KOT
-- ---------------------------------------------------------------------
CREATE TABLE orders (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id   uuid NOT NULL REFERENCES outlets(id),
    order_no    int NOT NULL,                               -- running number per outlet per day
    order_date  date NOT NULL DEFAULT current_date,
    order_type  text NOT NULL CHECK (order_type IN ('dine_in','takeaway','delivery')),
    source      text NOT NULL DEFAULT 'pos' CHECK (source IN ('pos','waiter','qr')),
    table_id    uuid REFERENCES dining_tables(id),
    customer_name  text,
    customer_phone text,
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','billed','paid','cancelled')),
    created_by  uuid REFERENCES users(id),
    notes       text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, order_date, order_no)
);
CREATE INDEX idx_orders_outlet_status ON orders(outlet_id, status);
CREATE INDEX idx_orders_table_open ON orders(table_id) WHERE status IN ('open','billed');

CREATE TABLE kots (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id   uuid NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    outlet_id  uuid NOT NULL REFERENCES outlets(id),
    kot_no     int NOT NULL,                                -- running per outlet per day
    kot_date   date NOT NULL DEFAULT current_date,
    status     text NOT NULL DEFAULT 'new' CHECK (status IN ('pending_approval','new','preparing','ready','served','cancelled')),
    created_by uuid REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, kot_date, kot_no)
);
CREATE INDEX idx_kots_outlet_status ON kots(outlet_id, status);

CREATE TABLE order_items (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id    uuid NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    kot_id      uuid REFERENCES kots(id) ON DELETE SET NULL,
    item_id     uuid NOT NULL REFERENCES items(id),
    name        text NOT NULL,                              -- snapshot
    variant_name text,
    unit_price  bigint NOT NULL CHECK (unit_price >= 0),    -- snapshot incl. variant
    modifiers   jsonb NOT NULL DEFAULT '[]'::jsonb,         -- [{name,price}]
    modifiers_total bigint NOT NULL DEFAULT 0,
    quantity    int NOT NULL CHECK (quantity > 0),
    outside_gst boolean NOT NULL DEFAULT false,             -- snapshot
    note        text,
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','void')),
    void_reason text,
    voided_by   uuid REFERENCES users(id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_order_items_order ON order_items(order_id);

-- ---------------------------------------------------------------------
-- Bills and payments (GST snapshot stored on the bill)
-- ---------------------------------------------------------------------
CREATE TABLE invoice_counters (
    outlet_id   uuid NOT NULL REFERENCES outlets(id),
    fin_year    text NOT NULL,                              -- '25-26'
    last_number int NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, fin_year)
);

CREATE TABLE bills (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id        uuid NOT NULL REFERENCES orders(id),
    outlet_id       uuid NOT NULL REFERENCES outlets(id),
    invoice_no      text NOT NULL,                          -- OUT1/25-26/000123
    document_type   text NOT NULL DEFAULT 'tax_invoice' CHECK (document_type IN ('tax_invoice','bill_of_supply')),
    -- snapshot of tax settings at billing time
    tax_mode        text NOT NULL,
    gst_rate_bp     int  NOT NULL,
    price_mode      text NOT NULL,
    service_charge_bp int NOT NULL DEFAULT 0,
    -- amounts in paise
    subtotal        bigint NOT NULL,
    discount_type   text CHECK (discount_type IN ('percent','flat')),
    discount_value  bigint NOT NULL DEFAULT 0,              -- percent in basis points, or flat paise
    discount_amount bigint NOT NULL DEFAULT 0,
    service_charge  bigint NOT NULL DEFAULT 0,
    taxable_value   bigint NOT NULL,
    cgst            bigint NOT NULL DEFAULT 0,
    sgst            bigint NOT NULL DEFAULT 0,
    non_gst_amount  bigint NOT NULL DEFAULT 0,              -- outside_gst items total
    round_off       bigint NOT NULL DEFAULT 0,
    grand_total     bigint NOT NULL,                        -- payable
    status          text NOT NULL DEFAULT 'unpaid' CHECK (status IN ('unpaid','paid','void')),
    generated_by    uuid REFERENCES users(id),
    discount_by     uuid REFERENCES users(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    paid_at         timestamptz,
    UNIQUE (outlet_id, invoice_no)
);
CREATE INDEX idx_bills_outlet_time ON bills(outlet_id, created_at DESC);

CREATE TABLE payments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bill_id    uuid NOT NULL REFERENCES bills(id) ON DELETE CASCADE,
    outlet_id  uuid NOT NULL REFERENCES outlets(id),
    method     text NOT NULL CHECK (method IN ('cash','upi','card','other')),
    amount     bigint NOT NULL CHECK (amount > 0),
    reference  text,
    received_by uuid REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE shifts (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id     uuid NOT NULL REFERENCES outlets(id),
    opened_by     uuid NOT NULL REFERENCES users(id),
    opening_cash  bigint NOT NULL DEFAULT 0,
    closed_by     uuid REFERENCES users(id),
    closing_cash  bigint,
    expected_cash bigint,
    opened_at     timestamptz NOT NULL DEFAULT now(),
    closed_at     timestamptz
);

-- ---------------------------------------------------------------------
-- Secure QR ordering
--   table token -> table_session (opened/approved by staff) -> device sessions
-- ---------------------------------------------------------------------
CREATE TABLE table_sessions (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id),
    table_id   uuid NOT NULL REFERENCES dining_tables(id),
    order_id   uuid REFERENCES orders(id),
    table_pin  text NOT NULL,                               -- 4 digits for friends to join
    status     text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','closed','rejected')),
    approved_by uuid REFERENCES users(id),
    opened_at  timestamptz NOT NULL DEFAULT now(),
    closed_at  timestamptz,
    expires_at timestamptz NOT NULL
);
-- only ONE live session per table
CREATE UNIQUE INDEX uq_table_session_live ON table_sessions(table_id) WHERE status IN ('pending','active');

CREATE TABLE device_sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  uuid NOT NULL REFERENCES table_sessions(id) ON DELETE CASCADE,
    token_hash  text NOT NULL UNIQUE,                       -- cookie value is hashed at rest
    ip          text,
    user_agent  text,
    status      text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','revoked')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_categories_u BEFORE UPDATE ON categories FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_items_u      BEFORE UPDATE ON items      FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_orders_u     BEFORE UPDATE ON orders     FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_kots_u       BEFORE UPDATE ON kots       FOR EACH ROW EXECUTE FUNCTION set_updated_at();
