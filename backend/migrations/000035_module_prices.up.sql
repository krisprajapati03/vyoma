-- Price list for the sellable modules. A plan is a bundle of modules; these prices only SUGGEST the plan price
-- in the CRM (core = the always-included billing/POS base). 0 until the owner sets them.
CREATE TABLE module_prices (
    module        text PRIMARY KEY,
    price_monthly bigint NOT NULL DEFAULT 0 CHECK (price_monthly >= 0),  -- paise, before GST
    price_yearly  bigint NOT NULL DEFAULT 0 CHECK (price_yearly >= 0),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
INSERT INTO module_prices (module) VALUES
    ('core'), ('staff_mgmt'), ('hr'), ('payroll'), ('expenses'), ('inventory'), ('reports'), ('qr_ordering');
