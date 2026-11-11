CREATE TABLE expense_categories (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    name       text NOT NULL,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_expense_categories_name ON expense_categories(outlet_id, lower(name));

CREATE TABLE expenses (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id    uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    category_id  uuid NOT NULL REFERENCES expense_categories(id) ON DELETE RESTRICT,
    expense_date date NOT NULL,
    amount       bigint NOT NULL CHECK (amount > 0),   -- paise
    paid_via     text CHECK (paid_via IN ('cash','upi','bank','card')),
    note         text,
    created_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_expenses_outlet_date ON expenses(outlet_id, expense_date DESC);
CREATE INDEX idx_expenses_category ON expenses(category_id);
CREATE TRIGGER trg_expense_categories_u BEFORE UPDATE ON expense_categories FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_expenses_u BEFORE UPDATE ON expenses FOR EACH ROW EXECUTE FUNCTION set_updated_at();
