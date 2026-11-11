-- Inventory: raw materials, suppliers, purchases, stock ledger, recipes (all per outlet)
CREATE TABLE inv_materials (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id     uuid NOT NULL REFERENCES outlets(id),
    name          text NOT NULL,
    unit          text NOT NULL CHECK (unit IN ('kg','g','l','ml','pcs')),   -- base unit, stock is kept in this unit
    display_unit  text CHECK (display_unit IN ('kg','g','l','ml','pcs')),    -- optional friendlier unit (g<->kg, ml<->l)
    current_stock numeric(14,3) NOT NULL DEFAULT 0,                          -- may go negative after sales
    min_stock     numeric(14,3) NOT NULL DEFAULT 0 CHECK (min_stock >= 0),
    cost_per_unit bigint NOT NULL DEFAULT 0 CHECK (cost_per_unit >= 0),      -- paise per base unit (weighted average)
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_inv_materials_name ON inv_materials(outlet_id, lower(name)) WHERE is_active;
CREATE TRIGGER trg_inv_materials_u BEFORE UPDATE ON inv_materials FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE inv_suppliers (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id),
    name       text NOT NULL,
    phone      text,
    gstin      text,
    address    text,
    notes      text,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_inv_suppliers_outlet ON inv_suppliers(outlet_id);
CREATE TRIGGER trg_inv_suppliers_u BEFORE UPDATE ON inv_suppliers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE inv_purchases (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id      uuid NOT NULL REFERENCES outlets(id),
    supplier_id    uuid REFERENCES inv_suppliers(id),
    invoice_no     text,
    purchase_date  date NOT NULL DEFAULT current_date,
    note           text,
    payment_status text NOT NULL DEFAULT 'paid' CHECK (payment_status IN ('paid','unpaid','partial')),
    total          bigint NOT NULL DEFAULT 0,
    status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled')),
    created_by     uuid REFERENCES users(id),
    cancelled_at   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_inv_purchases_outlet ON inv_purchases(outlet_id, purchase_date DESC);
CREATE TRIGGER trg_inv_purchases_u BEFORE UPDATE ON inv_purchases FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE inv_purchase_lines (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    purchase_id uuid NOT NULL REFERENCES inv_purchases(id) ON DELETE CASCADE,
    material_id uuid NOT NULL REFERENCES inv_materials(id),
    quantity    numeric(14,3) NOT NULL CHECK (quantity > 0),
    unit_cost   bigint NOT NULL CHECK (unit_cost >= 0),
    line_total  bigint NOT NULL
);
CREATE INDEX idx_inv_purchase_lines_p ON inv_purchase_lines(purchase_id);

CREATE TABLE inv_movements (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id     uuid NOT NULL REFERENCES outlets(id),
    material_id   uuid NOT NULL REFERENCES inv_materials(id),
    type          text NOT NULL CHECK (type IN ('purchase','sale','wastage','adjustment','opening')),
    quantity      numeric(14,3) NOT NULL,              -- signed: + adds stock, - removes
    balance_after numeric(14,3) NOT NULL,
    ref_type      text,                                -- 'purchase' | 'order'
    ref_id        uuid,
    reason        text,
    created_by    uuid REFERENCES users(id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_inv_mov_outlet_time ON inv_movements(outlet_id, created_at DESC);
CREATE INDEX idx_inv_mov_material ON inv_movements(material_id, created_at DESC);
-- one sale deduction per material per order (idempotency safety net)
CREATE UNIQUE INDEX uq_inv_mov_sale ON inv_movements(material_id, ref_id) WHERE type = 'sale';

CREATE TABLE inv_recipe_lines (
    outlet_id   uuid NOT NULL REFERENCES outlets(id),
    item_id     uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    material_id uuid NOT NULL REFERENCES inv_materials(id),
    quantity    numeric(14,3) NOT NULL CHECK (quantity > 0),   -- per ONE portion, in the material's base unit
    PRIMARY KEY (outlet_id, item_id, material_id)
);
