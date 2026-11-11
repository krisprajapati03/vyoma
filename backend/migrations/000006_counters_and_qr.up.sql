-- order / KOT running numbers per outlet per (Indian) business day
CREATE TABLE order_counters (
    outlet_id uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    day       date NOT NULL,
    last      int  NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, day)
);
CREATE TABLE kot_counters (
    outlet_id uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    day       date NOT NULL,
    last      int  NOT NULL DEFAULT 0,
    PRIMARY KEY (outlet_id, day)
);

-- only ONE live (non-void) bill per order
CREATE UNIQUE INDEX uq_bill_order_active ON bills(order_id) WHERE status <> 'void';

-- QR device lock-out after wrong table PINs
ALTER TABLE device_sessions ADD COLUMN failed_attempts int NOT NULL DEFAULT 0;
ALTER TABLE device_sessions ADD COLUMN locked_until timestamptz;
ALTER TABLE device_sessions ADD COLUMN guest_name text;
CREATE INDEX idx_device_sessions_session ON device_sessions(session_id);

-- who added a line (staff): useful for staff performance
ALTER TABLE order_items ADD COLUMN added_by uuid REFERENCES users(id);
