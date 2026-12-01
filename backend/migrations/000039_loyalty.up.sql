-- Customer loyalty (points). Customers belong to the BRAND (a customer earns at one outlet, spends at another).
CREATE TABLE customers (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    brand_id      uuid NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    phone         text NOT NULL,                       -- 10 digit Indian mobile, digits only
    name          text,
    points        bigint NOT NULL DEFAULT 0 CHECK (points >= 0),
    visits        int NOT NULL DEFAULT 0,
    total_spent   bigint NOT NULL DEFAULT 0,           -- paise, paid bills
    last_visit_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (brand_id, phone)
);
CREATE TRIGGER customers_updated BEFORE UPDATE ON customers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE loyalty_ledger (                           -- every point that moved, never edited
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id   uuid NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    bill_id       uuid REFERENCES bills(id),
    kind          text NOT NULL CHECK (kind IN ('earn','redeem','adjust')),
    points        bigint NOT NULL,                      -- + earned / - spent
    balance_after bigint NOT NULL,
    note          text,
    created_by    uuid REFERENCES users(id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_loyalty_ledger_customer ON loyalty_ledger(customer_id, created_at DESC);
CREATE UNIQUE INDEX uq_loyalty_one_earn_per_bill ON loyalty_ledger(bill_id) WHERE kind = 'earn';

-- Brand settings. earn: points per 100 rupees paid. redeem: paise of discount one point is worth.
ALTER TABLE brands ADD COLUMN loyalty_enabled        boolean NOT NULL DEFAULT false;
ALTER TABLE brands ADD COLUMN loyalty_earn_per_100   int     NOT NULL DEFAULT 5  CHECK (loyalty_earn_per_100 BETWEEN 0 AND 1000);
ALTER TABLE brands ADD COLUMN loyalty_point_value    int     NOT NULL DEFAULT 100 CHECK (loyalty_point_value BETWEEN 1 AND 100000);
ALTER TABLE brands ADD COLUMN loyalty_min_redeem     int     NOT NULL DEFAULT 50 CHECK (loyalty_min_redeem >= 0);
ALTER TABLE brands ADD COLUMN loyalty_max_redeem_bp  int     NOT NULL DEFAULT 5000 CHECK (loyalty_max_redeem_bp BETWEEN 0 AND 10000); -- of the bill

ALTER TABLE orders ADD COLUMN customer_id uuid REFERENCES customers(id);
ALTER TABLE bills  ADD COLUMN loyalty_points bigint NOT NULL DEFAULT 0;     -- points redeemed on this bill
ALTER TABLE bills  ADD COLUMN loyalty_amount bigint NOT NULL DEFAULT 0;     -- paise of discount they gave
