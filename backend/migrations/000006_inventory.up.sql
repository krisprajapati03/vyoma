-- =====================================================================
-- 000006 INVENTORY schema: raw materials, suppliers, purchases, stock ledger, recipes (all per outlet)
-- =====================================================================

CREATE TABLE inventory.materials (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id     bigint NOT NULL REFERENCES core.outlets(id),
    name          text NOT NULL,
    unit          text NOT NULL CHECK (unit IN ('kg','g','l','ml','pcs')),   -- base unit, stock is kept in this unit
    display_unit  text CHECK (display_unit IN ('kg','g','l','ml','pcs')),    -- friendlier unit (g<->kg, ml<->l)
    current_stock numeric(14,3) NOT NULL DEFAULT 0,                          -- may go negative after sales
    min_stock     numeric(14,3) NOT NULL DEFAULT 0 CHECK (min_stock >= 0),
    cost_per_unit bigint NOT NULL DEFAULT 0 CHECK (cost_per_unit >= 0),      -- paise per base unit (weighted average)
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX materials_name_uq ON inventory.materials(outlet_id, lower(name)) WHERE is_active;

CREATE TABLE inventory.suppliers (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id),
    name       text NOT NULL,
    phone      text,
    gstin      text,
    address    text,
    notes      text,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX suppliers_outlet_idx ON inventory.suppliers(outlet_id);

CREATE TABLE inventory.purchases (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id      bigint NOT NULL REFERENCES core.outlets(id),
    supplier_id    bigint REFERENCES inventory.suppliers(id),
    invoice_no     text,
    purchase_date  date NOT NULL DEFAULT current_date,
    note           text,
    payment_status text NOT NULL DEFAULT 'paid' CHECK (payment_status IN ('paid','unpaid','partial')),
    total          bigint NOT NULL DEFAULT 0,
    status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled')),
    created_by     bigint REFERENCES core.users(id),
    cancelled_at   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX purchases_outlet_idx ON inventory.purchases(outlet_id, purchase_date DESC);

CREATE TABLE inventory.purchase_lines (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    purchase_id bigint NOT NULL REFERENCES inventory.purchases(id) ON DELETE CASCADE,
    material_id bigint NOT NULL REFERENCES inventory.materials(id),
    quantity    numeric(14,3) NOT NULL CHECK (quantity > 0),
    unit_cost   bigint NOT NULL CHECK (unit_cost >= 0),
    line_total  bigint NOT NULL
);
CREATE INDEX purchase_lines_purchase_idx ON inventory.purchase_lines(purchase_id);

CREATE TABLE inventory.movements (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id     bigint NOT NULL REFERENCES core.outlets(id),
    material_id   bigint NOT NULL REFERENCES inventory.materials(id),
    type          text NOT NULL CHECK (type IN ('purchase','sale','wastage','adjustment','opening')),
    quantity      numeric(14,3) NOT NULL,                   -- signed: + adds stock, - removes
    balance_after numeric(14,3) NOT NULL,
    ref_type      text,                                     -- 'purchase' | 'order'
    ref_id        bigint,                                   -- id of that purchase / order
    reason        text,
    created_by    bigint REFERENCES core.users(id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX movements_outlet_time_idx   ON inventory.movements(outlet_id, created_at DESC);
CREATE INDEX movements_material_time_idx ON inventory.movements(material_id, created_at DESC);
-- one sale deduction per material per order (safety net against double deduction)
CREATE UNIQUE INDEX movements_sale_uq ON inventory.movements(material_id, ref_id) WHERE type = 'sale';

CREATE TABLE inventory.recipe_lines (
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    item_id     bigint NOT NULL REFERENCES catalog.items(id) ON DELETE CASCADE,
    material_id bigint NOT NULL REFERENCES inventory.materials(id),
    quantity    numeric(14,3) NOT NULL CHECK (quantity > 0),   -- per ONE portion, in the material's base unit
    PRIMARY KEY (outlet_id, item_id, material_id)
);

CREATE TRIGGER materials_updated BEFORE UPDATE ON inventory.materials FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER suppliers_updated BEFORE UPDATE ON inventory.suppliers FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER purchases_updated BEFORE UPDATE ON inventory.purchases FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
