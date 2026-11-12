-- Optional per-outlet network lock: when outlets.ip_lock is on, POS-app staff (cashier, waiter, kitchen)
-- can sign in and work only from the public IP addresses listed here (the shop's internet connection).
-- Owner / manager (Admin app) are never blocked, so they can always fix the list.

ALTER TABLE outlets ADD COLUMN ip_lock boolean NOT NULL DEFAULT false;

CREATE TABLE outlet_allowed_ips (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outlet_id  uuid NOT NULL REFERENCES outlets(id) ON DELETE CASCADE,
    cidr       cidr NOT NULL,                  -- a single IP is stored as /32 (IPv6: /128)
    label      text,
    created_by uuid REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_id, cidr)
);
CREATE INDEX outlet_allowed_ips_outlet_idx ON outlet_allowed_ips (outlet_id);
