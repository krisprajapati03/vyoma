-- QR menu look, pay-first QR orders, online payment keys and phone (web push) notifications.

ALTER TABLE core.outlets
    -- colour of the customer QR menu, chosen in the Admin app (#rrggbb)
    ADD COLUMN qr_accent text NOT NULL DEFAULT '#c2470a' CHECK (qr_accent ~ '^#[0-9a-f]{6}$'),
    -- true: a guest pays first, and only a confirmed payment sends the order to the kitchen
    ADD COLUMN qr_pay_first boolean NOT NULL DEFAULT true;

-- Each restaurant's own Razorpay account: the money goes straight to them, never through us.
CREATE TABLE core.payment_gateways (
    outlet_id  bigint PRIMARY KEY REFERENCES core.outlets(id) ON DELETE CASCADE,
    key_id     text  NOT NULL,
    key_secret bytea NOT NULL,                              -- encrypted by the API, never sent back to a browser
    updated_by bigint REFERENCES core.users(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A priced cart waiting for its payment. Nothing is in pos.* (no order, no KOT, no bill) until it is paid.
CREATE TABLE qr.checkouts (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id         bigint NOT NULL REFERENCES core.outlets(id),
    table_id          bigint NOT NULL REFERENCES catalog.dining_tables(id),
    device_session_id bigint NOT NULL REFERENCES qr.device_sessions(id),
    method            text   NOT NULL CHECK (method IN ('online','upi','counter')),
    status            text   NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','cancelled')),
    quote             jsonb  NOT NULL,                      -- lines, prices and tax settings as the guest saw them
    amount            bigint NOT NULL CHECK (amount > 0),   -- paise
    gateway_order_id  text UNIQUE,
    claimed_at        timestamptz,                          -- the guest says "I have paid" (UPI); staff still confirm
    checked_at        timestamptz,                          -- last time we asked the gateway
    confirmed_by      bigint REFERENCES core.users(id),
    order_id          bigint REFERENCES pos.orders(id),
    kot_id            bigint REFERENCES pos.kots(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    paid_at           timestamptz
);
CREATE UNIQUE INDEX checkouts_device_pending_uq ON qr.checkouts(device_session_id) WHERE status = 'pending';
CREATE INDEX checkouts_outlet_pending_idx ON qr.checkouts(outlet_id) WHERE status = 'pending';
CREATE INDEX checkouts_gateway_idx ON qr.checkouts(created_at) WHERE method = 'online' AND status <> 'paid';
CREATE INDEX kots_device_idx ON pos.kots(device_session_id) WHERE device_session_id IS NOT NULL;

-- Phones that asked for notifications: a guest's phone, or a staff member's (Admin app).
CREATE TABLE notify.push_subscriptions (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id           bigint REFERENCES core.users(id) ON DELETE CASCADE,
    outlet_id         bigint REFERENCES core.outlets(id) ON DELETE CASCADE,
    device_session_id bigint REFERENCES qr.device_sessions(id) ON DELETE CASCADE,
    endpoint          text NOT NULL UNIQUE,
    p256dh            text NOT NULL,
    auth              text NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((user_id IS NOT NULL AND outlet_id IS NOT NULL) <> (device_session_id IS NOT NULL))
);
CREATE INDEX push_user_idx   ON notify.push_subscriptions(outlet_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX push_device_idx ON notify.push_subscriptions(device_session_id) WHERE device_session_id IS NOT NULL;

-- The server's own push identity (VAPID), created by itself on first start.
CREATE TABLE notify.push_identity (
    id          int  PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    private_key text NOT NULL
);
