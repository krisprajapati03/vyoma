-- =====================================================================
-- 000005 Orders extras: payment->shift link, notifications, QR order source
-- =====================================================================

ALTER TABLE payments ADD COLUMN shift_id uuid REFERENCES shifts(id);
CREATE INDEX idx_payments_shift ON payments(shift_id);

-- one open cash shift per cashier
CREATE UNIQUE INDEX uq_shift_open_per_user ON shifts(outlet_id, opened_by) WHERE closed_at IS NULL;

ALTER TABLE orders ADD COLUMN bill_requested_at timestamptz;
ALTER TABLE orders ADD COLUMN closed_at timestamptz;

-- KOT can come from staff or from a customer's phone (needs approval first)
ALTER TABLE kots ADD COLUMN source text NOT NULL DEFAULT 'staff' CHECK (source IN ('staff','qr'));
ALTER TABLE kots ADD COLUMN device_session_id uuid REFERENCES device_sessions(id);
ALTER TABLE kots ADD COLUMN served_at timestamptz;
ALTER TABLE kots ADD COLUMN ready_at timestamptz;

-- in-app notifications (also pushed live over WebSocket)
CREATE TABLE notifications (
    id         bigserial PRIMARY KEY,
    outlet_id  uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    audience   text[] NOT NULL,                 -- role codes that should see it, e.g. {kitchen}
    type       text NOT NULL,                   -- kot.new, kot.ready, bill.requested, qr.request, qr.order ...
    title      text NOT NULL,
    body       text,
    data       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_notifications_outlet_time ON notifications(outlet_id, created_at DESC);

CREATE TABLE notification_reads (
    user_id         uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    notification_id bigint NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, notification_id)
);

-- QR sessions: keep what the first scanner asked
ALTER TABLE table_sessions ADD COLUMN guest_name text;
ALTER TABLE device_sessions ADD COLUMN is_owner boolean NOT NULL DEFAULT false;
