-- =====================================================================
-- 000004 POS schema: orders, KOT, bills, payments, cash shifts.
-- Tax is calculated on the bill (outlet GST setting). Order lines keep a snapshot of name and price.
-- orders.customer_id gets its foreign key in 000008 (loyalty); kots.device_session_id in 000005 (qr).
-- =====================================================================

CREATE TABLE pos.orders (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    order_no    int  NOT NULL,                              -- running number per outlet per day
    order_date  date NOT NULL DEFAULT current_date,
    order_type  text NOT NULL CHECK (order_type IN ('dine_in','takeaway','delivery')),
    source      text NOT NULL DEFAULT 'pos' CHECK (source IN ('pos','waiter','qr')),
    table_id    bigint REFERENCES catalog.dining_tables(id),
    customer_id bigint,
    customer_name  text,
    customer_phone text,
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','billed','paid','cancelled')),
    created_by  bigint REFERENCES core.users(id),
    notes       text,
    bill_requested_at timestamptz,
    closed_at   timestamptz,
    cancelled_by  bigint REFERENCES core.users(id),
    cancel_reason text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, order_date, order_no)
);
CREATE INDEX orders_outlet_status_idx ON pos.orders(outlet_id, status);
CREATE INDEX orders_table_open_idx    ON pos.orders(table_id) WHERE status IN ('open','billed');

-- running numbers per outlet per (Indian) business day
CREATE TABLE pos.order_counters (
    outlet_id bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    day       date   NOT NULL,
    last      int    NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, day)
);
CREATE TABLE pos.kot_counters (
    outlet_id bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    day       date   NOT NULL,
    last      int    NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, day)
);

CREATE TABLE pos.kots (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id   bigint NOT NULL REFERENCES pos.orders(id) ON DELETE CASCADE,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id),
    kot_no     int  NOT NULL,                               -- running per outlet per day
    kot_date   date NOT NULL DEFAULT current_date,
    status     text NOT NULL DEFAULT 'new' CHECK (status IN ('pending_approval','new','preparing','ready','served','cancelled')),
    -- staff, or qr = typed by a guest on the phone (needs approval first)
    source     text NOT NULL DEFAULT 'staff' CHECK (source IN ('staff','qr')),
    device_session_id bigint,
    created_by bigint REFERENCES core.users(id),
    ready_at   timestamptz,
    served_at  timestamptz,
    cancelled_by  bigint REFERENCES core.users(id),
    cancelled_at  timestamptz,
    cancel_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, kot_date, kot_no)
);
CREATE INDEX kots_outlet_status_idx ON pos.kots(outlet_id, status);
CREATE INDEX kots_order_idx         ON pos.kots(order_id);

CREATE TABLE pos.order_items (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id     bigint NOT NULL REFERENCES pos.orders(id) ON DELETE CASCADE,
    kot_id       bigint REFERENCES pos.kots(id) ON DELETE SET NULL,
    item_id      bigint NOT NULL REFERENCES catalog.items(id),
    name         text NOT NULL,                             -- snapshot
    variant_name text,
    unit_price   bigint NOT NULL CHECK (unit_price >= 0),   -- snapshot, includes size and add-ons; for weight items the AMOUNT of the line
    modifiers    jsonb  NOT NULL DEFAULT '[]'::jsonb,       -- [{name,price}]
    modifiers_total bigint NOT NULL DEFAULT 0,
    quantity     int NOT NULL CHECK (quantity > 0),
    weight_g     int    CHECK (weight_g IS NULL OR weight_g > 0),          -- grams given (items sold by weight)
    rate_per_kg  bigint CHECK (rate_per_kg IS NULL OR rate_per_kg >= 0),   -- price per kg at that time
    outside_gst  boolean NOT NULL DEFAULT false,            -- snapshot
    note         text,
    status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','void')),
    void_reason  text,
    voided_by    bigint REFERENCES core.users(id),
    added_by     bigint REFERENCES core.users(id),          -- who added the line (staff performance)
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_items_order_idx ON pos.order_items(order_id);
CREATE INDEX order_items_kot_idx   ON pos.order_items(kot_id);

-- invoice numbers per outlet per financial year
CREATE TABLE pos.invoice_counters (
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    fin_year    text   NOT NULL,                            -- '25-26'
    last_number int    NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, fin_year)
);

CREATE TABLE pos.bills (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id        bigint NOT NULL REFERENCES pos.orders(id),
    outlet_id       bigint NOT NULL REFERENCES core.outlets(id),
    invoice_no      text   NOT NULL,                        -- OUT1/25-26/000123
    document_type   text   NOT NULL DEFAULT 'tax_invoice' CHECK (document_type IN ('tax_invoice','bill_of_supply')),
    -- snapshot of the tax settings at billing time
    tax_mode        text NOT NULL,
    gst_rate_bp     int  NOT NULL,
    price_mode      text NOT NULL,
    service_charge_bp int NOT NULL DEFAULT 0,
    -- amounts in paise
    subtotal        bigint NOT NULL,
    discount_type   text CHECK (discount_type IN ('percent','flat')),
    discount_value  bigint NOT NULL DEFAULT 0,              -- percent in basis points, or flat paise
    discount_amount bigint NOT NULL DEFAULT 0,
    loyalty_points  bigint NOT NULL DEFAULT 0,              -- points redeemed on this bill
    loyalty_amount  bigint NOT NULL DEFAULT 0,              -- paise of discount those points gave
    service_charge  bigint NOT NULL DEFAULT 0,
    taxable_value   bigint NOT NULL,
    cgst            bigint NOT NULL DEFAULT 0,
    sgst            bigint NOT NULL DEFAULT 0,
    non_gst_amount  bigint NOT NULL DEFAULT 0,              -- outside_gst items total
    round_off       bigint NOT NULL DEFAULT 0,
    grand_total     bigint NOT NULL,                        -- payable
    status          text NOT NULL DEFAULT 'unpaid' CHECK (status IN ('unpaid','paid','void')),
    generated_by    bigint REFERENCES core.users(id),
    discount_by     bigint REFERENCES core.users(id),
    -- long random token of the WhatsApp bill link (never the bill id), made when the cashier presses Send
    share_token     text UNIQUE,
    created_at      timestamptz NOT NULL DEFAULT now(),
    paid_at         timestamptz,
    UNIQUE (outlet_id, invoice_no)
);
CREATE INDEX bills_outlet_time_idx ON pos.bills(outlet_id, created_at DESC);
-- only ONE live (non-void) bill per order
CREATE UNIQUE INDEX bills_order_active_uq ON pos.bills(order_id) WHERE status <> 'void';

CREATE TABLE pos.shifts (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id     bigint NOT NULL REFERENCES core.outlets(id),
    opened_by     bigint NOT NULL REFERENCES core.users(id),
    opening_cash  bigint NOT NULL DEFAULT 0,
    closed_by     bigint REFERENCES core.users(id),
    closing_cash  bigint,
    expected_cash bigint,
    opened_at     timestamptz NOT NULL DEFAULT now(),
    closed_at     timestamptz
);
-- one open cash shift per cashier
CREATE UNIQUE INDEX shifts_open_per_user_uq ON pos.shifts(outlet_id, opened_by) WHERE closed_at IS NULL;

CREATE TABLE pos.payments (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    bill_id     bigint NOT NULL REFERENCES pos.bills(id) ON DELETE CASCADE,
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    shift_id    bigint REFERENCES pos.shifts(id),
    method      text   NOT NULL CHECK (method IN ('cash','upi','card','other')),
    amount      bigint NOT NULL CHECK (amount > 0),
    reference   text,
    received_by bigint REFERENCES core.users(id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_bill_idx  ON pos.payments(bill_id);
CREATE INDEX payments_shift_idx ON pos.payments(shift_id);

CREATE TRIGGER orders_updated BEFORE UPDATE ON pos.orders FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER kots_updated   BEFORE UPDATE ON pos.kots   FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
