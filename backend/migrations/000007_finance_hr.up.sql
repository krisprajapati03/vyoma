-- =====================================================================
-- 000007 FINANCE + HR schemas
--   finance  expenses (also written by payroll when a salary is paid)
--   hr       employees, attendance, salary advances, payroll
-- Money is bigint paise.
-- =====================================================================

CREATE TABLE finance.expense_categories (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    name       text NOT NULL,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX expense_categories_name_uq ON finance.expense_categories(outlet_id, lower(name));

CREATE TABLE finance.expenses (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id    bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    category_id  bigint NOT NULL REFERENCES finance.expense_categories(id) ON DELETE RESTRICT,
    expense_date date   NOT NULL,
    amount       bigint NOT NULL CHECK (amount > 0),       -- paise
    paid_via     text CHECK (paid_via IN ('cash','upi','bank','card')),
    note         text,
    created_by   bigint REFERENCES core.users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX expenses_outlet_date_idx ON finance.expenses(outlet_id, expense_date DESC);
CREATE INDEX expenses_category_idx    ON finance.expenses(category_id);

CREATE TRIGGER expense_categories_updated BEFORE UPDATE ON finance.expense_categories FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER expenses_updated           BEFORE UPDATE ON finance.expenses           FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();

CREATE TABLE hr.employees (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id    bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    user_id      bigint REFERENCES core.users(id) ON DELETE SET NULL,    -- set when the employee also has a login
    name         text NOT NULL,
    phone        text,
    designation  text,
    joining_date date,
    salary_type  text NOT NULL DEFAULT 'monthly' CHECK (salary_type IN ('monthly','daily')),
    base_salary  bigint NOT NULL DEFAULT 0 CHECK (base_salary >= 0),     -- paise per month or per day
    is_active    boolean NOT NULL DEFAULT true,
    notes        text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX employees_outlet_idx ON hr.employees(outlet_id, is_active);
CREATE UNIQUE INDEX employees_user_uq ON hr.employees(outlet_id, user_id) WHERE user_id IS NOT NULL;

CREATE TABLE hr.attendance (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES hr.employees(id) ON DELETE CASCADE,
    att_date    date   NOT NULL,
    status      text   NOT NULL CHECK (status IN ('present','absent','half_day','leave')),
    check_in    time,
    check_out   time,
    note        text,
    marked_by   bigint REFERENCES core.users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, att_date)
);
CREATE INDEX attendance_outlet_date_idx ON hr.attendance(outlet_id, att_date);

CREATE TABLE hr.salary_advances (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id    bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    employee_id  bigint NOT NULL REFERENCES hr.employees(id) ON DELETE RESTRICT,
    advance_date date   NOT NULL,
    amount       bigint NOT NULL CHECK (amount > 0),                      -- paise
    recovered    bigint NOT NULL DEFAULT 0 CHECK (recovered >= 0 AND recovered <= amount),
    note         text,
    created_by   bigint REFERENCES core.users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX salary_advances_employee_idx ON hr.salary_advances(employee_id, advance_date);
CREATE INDEX salary_advances_outlet_idx   ON hr.salary_advances(outlet_id, advance_date DESC);

CREATE TABLE hr.payroll_lines (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id        bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    employee_id      bigint NOT NULL REFERENCES hr.employees(id) ON DELETE RESTRICT,
    month            date   NOT NULL CHECK (extract(day from month) = 1),   -- first day of the month
    status           text   NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','paid')),
    salary_type      text   NOT NULL CHECK (salary_type IN ('monthly','daily')),
    base_salary      bigint NOT NULL,                       -- rate used (paise per month or per day)
    days_in_month    int NOT NULL,
    present_days     int NOT NULL DEFAULT 0,
    half_days        int NOT NULL DEFAULT 0,
    leave_days       int NOT NULL DEFAULT 0,
    absent_days      int NOT NULL DEFAULT 0,
    unmarked_days    int NOT NULL DEFAULT 0,
    payable_units    int NOT NULL DEFAULT 0,                -- half-days: 2 = one full day
    base_pay         bigint NOT NULL DEFAULT 0,
    bonus            bigint NOT NULL DEFAULT 0 CHECK (bonus >= 0),
    deductions       bigint NOT NULL DEFAULT 0 CHECK (deductions >= 0),
    advance_recovery bigint NOT NULL DEFAULT 0 CHECK (advance_recovery >= 0),
    net_pay          bigint NOT NULL DEFAULT 0 CHECK (net_pay >= 0),
    note             text,
    paid_on          date,
    paid_via         text CHECK (paid_via IN ('cash','upi','bank')),
    expense_id       bigint REFERENCES finance.expenses(id) ON DELETE SET NULL,   -- the expense made when paid
    created_by       bigint REFERENCES core.users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, month)
);
CREATE INDEX payroll_lines_outlet_month_idx ON hr.payroll_lines(outlet_id, month);

CREATE TRIGGER employees_updated        BEFORE UPDATE ON hr.employees        FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER attendance_updated       BEFORE UPDATE ON hr.attendance       FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER salary_advances_updated  BEFORE UPDATE ON hr.salary_advances  FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER payroll_lines_updated    BEFORE UPDATE ON hr.payroll_lines    FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
