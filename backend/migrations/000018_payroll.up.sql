CREATE TABLE payroll_lines (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id        uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    employee_id      uuid NOT NULL REFERENCES employees(id) ON DELETE RESTRICT,
    month            date NOT NULL CHECK (extract(day from month) = 1),   -- first day of the month
    status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','paid')),
    salary_type      text NOT NULL CHECK (salary_type IN ('monthly','daily')),
    base_salary      bigint NOT NULL,            -- rate used (paise per month or per day)
    days_in_month    int NOT NULL,
    present_days     int NOT NULL DEFAULT 0,
    half_days        int NOT NULL DEFAULT 0,
    leave_days       int NOT NULL DEFAULT 0,
    absent_days      int NOT NULL DEFAULT 0,
    unmarked_days    int NOT NULL DEFAULT 0,
    payable_units    int NOT NULL DEFAULT 0,     -- half-days: 2 = one full day
    base_pay         bigint NOT NULL DEFAULT 0,
    bonus            bigint NOT NULL DEFAULT 0 CHECK (bonus >= 0),
    deductions       bigint NOT NULL DEFAULT 0 CHECK (deductions >= 0),
    advance_recovery bigint NOT NULL DEFAULT 0 CHECK (advance_recovery >= 0),
    net_pay          bigint NOT NULL DEFAULT 0 CHECK (net_pay >= 0),
    note             text,
    paid_on          date,
    paid_via         text CHECK (paid_via IN ('cash','upi','bank')),
    expense_id       uuid REFERENCES expenses(id) ON DELETE SET NULL,
    created_by       uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, month)
);
CREATE INDEX idx_payroll_outlet_month ON payroll_lines(outlet_id, month);
CREATE TRIGGER trg_payroll_lines_u BEFORE UPDATE ON payroll_lines FOR EACH ROW EXECUTE FUNCTION set_updated_at();
