-- =====================================================================
-- 000005 QR + NOTIFY schemas
-- QR ordering:   table token -> table session (opened / approved by staff) -> guest device sessions
-- Notifications: in-app, pushed live to the staff screens
-- =====================================================================

CREATE TABLE qr.table_sessions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    table_id    bigint NOT NULL REFERENCES catalog.dining_tables(id),
    order_id    bigint REFERENCES pos.orders(id),
    table_pin   text   NOT NULL,                            -- 4 digits for friends to join
    guest_name  text,                                       -- what the first scanner typed
    status      text   NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','closed','rejected')),
    approved_by bigint REFERENCES core.users(id),
    opened_at   timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz,
    expires_at  timestamptz NOT NULL
);
-- only ONE live session per table
CREATE UNIQUE INDEX table_sessions_live_uq ON qr.table_sessions(table_id) WHERE status IN ('pending','active');
CREATE INDEX table_sessions_outlet_idx ON qr.table_sessions(outlet_id, status);

CREATE TABLE qr.device_sessions (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id      bigint NOT NULL REFERENCES qr.table_sessions(id) ON DELETE CASCADE,
    token_hash      text   NOT NULL UNIQUE,                 -- the cookie value is stored hashed
    ip              text,
    user_agent      text,
    guest_name      text,
    is_owner        boolean NOT NULL DEFAULT false,
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','revoked')),
    failed_attempts int NOT NULL DEFAULT 0,                 -- lock-out after wrong table PINs
    locked_until    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_sessions_session_idx ON qr.device_sessions(session_id);

ALTER TABLE pos.kots ADD CONSTRAINT kots_device_session_fk
    FOREIGN KEY (device_session_id) REFERENCES qr.device_sessions(id);

CREATE TABLE notify.notifications (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    audience   text[] NOT NULL,                             -- role codes that should see it, e.g. {kitchen}
    type       text   NOT NULL,                             -- kot.new, kot.ready, bill.requested, qr.request ...
    title      text   NOT NULL,
    body       text,
    data       jsonb  NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_outlet_time_idx ON notify.notifications(outlet_id, created_at DESC);

CREATE TABLE notify.notification_reads (
    user_id         bigint NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    notification_id bigint NOT NULL REFERENCES notify.notifications(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, notification_id)
);
