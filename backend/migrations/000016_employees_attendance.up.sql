CREATE TABLE employees (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id    uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    user_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    name         text NOT NULL,
    phone        text,
    designation  text,
    joining_date date,
    salary_type  text NOT NULL DEFAULT 'monthly' CHECK (salary_type IN ('monthly','daily')),
    base_salary  bigint NOT NULL DEFAULT 0 CHECK (base_salary >= 0),  -- paise per month or per day
    is_active    boolean NOT NULL DEFAULT true,
    notes        text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_employees_outlet ON employees(outlet_id, is_active);
CREATE UNIQUE INDEX uq_employees_user ON employees(outlet_id, user_id) WHERE user_id IS NOT NULL;

CREATE TABLE attendance (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id   uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    employee_id uuid NOT NULL REFERENCES employees(id) ON DELETE CASCADE,
    att_date    date NOT NULL,
    status      text NOT NULL CHECK (status IN ('present','absent','half_day','leave')),
    check_in    time,
    check_out   time,
    note        text,
    marked_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, att_date)
);
CREATE INDEX idx_attendance_outlet_date ON attendance(outlet_id, att_date);
CREATE TRIGGER trg_employees_u BEFORE UPDATE ON employees FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_attendance_u BEFORE UPDATE ON attendance FOR EACH ROW EXECUTE FUNCTION set_updated_at();
