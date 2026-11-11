CREATE TABLE salary_advances (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id    uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    employee_id  uuid NOT NULL REFERENCES employees(id) ON DELETE RESTRICT,
    advance_date date NOT NULL,
    amount       bigint NOT NULL CHECK (amount > 0),            -- paise
    recovered    bigint NOT NULL DEFAULT 0 CHECK (recovered >= 0 AND recovered <= amount),
    note         text,
    created_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_advances_employee ON salary_advances(employee_id, advance_date);
CREATE INDEX idx_advances_outlet ON salary_advances(outlet_id, advance_date DESC);
CREATE TRIGGER trg_salary_advances_u BEFORE UPDATE ON salary_advances FOR EACH ROW EXECUTE FUNCTION set_updated_at();
