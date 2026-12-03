-- =====================================================================
-- 000008 LOYALTY schema: customers and points.
-- Customers belong to the BRAND (earn at one outlet, spend at another). Brand settings live in core.brands.
-- =====================================================================

CREATE TABLE loyalty.customers (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id      bigint NOT NULL REFERENCES core.brands(id) ON DELETE CASCADE,
    phone         text   NOT NULL,                     -- 10 digit Indian mobile, digits only
    name          text,
    points        bigint NOT NULL DEFAULT 0 CHECK (points >= 0),
    visits        int    NOT NULL DEFAULT 0,
    total_spent   bigint NOT NULL DEFAULT 0,           -- paise, paid bills
    last_visit_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (brand_id, phone)
);

CREATE TABLE loyalty.ledger (                          -- every point that moved, never edited
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id   bigint NOT NULL REFERENCES loyalty.customers(id) ON DELETE CASCADE,
    bill_id       bigint REFERENCES pos.bills(id),
    kind          text   NOT NULL CHECK (kind IN ('earn','redeem','adjust')),
    points        bigint NOT NULL,                     -- + earned / - spent
    balance_after bigint NOT NULL,
    note          text,
    created_by    bigint REFERENCES core.users(id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ledger_customer_idx ON loyalty.ledger(customer_id, created_at DESC);
CREATE UNIQUE INDEX ledger_one_earn_per_bill_uq ON loyalty.ledger(bill_id) WHERE kind = 'earn';

ALTER TABLE pos.orders ADD CONSTRAINT orders_customer_fk FOREIGN KEY (customer_id) REFERENCES loyalty.customers(id);

CREATE TRIGGER customers_updated BEFORE UPDATE ON loyalty.customers FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
