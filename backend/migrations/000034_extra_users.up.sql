-- Extra users: a plan includes max_users; a restaurant may buy more, charged per extra user on every billing cycle.
-- extra_user_* = price in paise per extra user per cycle, before GST. 0 means the plan does not sell extra users.
ALTER TABLE plans
    ADD COLUMN extra_user_monthly bigint NOT NULL DEFAULT 0 CHECK (extra_user_monthly >= 0),
    ADD COLUMN extra_user_yearly  bigint NOT NULL DEFAULT 0 CHECK (extra_user_yearly >= 0);

-- seats bought on top of the plan; the allowed users are plans.max_users + subscriptions.extra_users
ALTER TABLE subscriptions
    ADD COLUMN extra_users int NOT NULL DEFAULT 0 CHECK (extra_users BETWEEN 0 AND 1000);
