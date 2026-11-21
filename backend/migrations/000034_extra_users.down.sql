ALTER TABLE subscriptions DROP COLUMN IF EXISTS extra_users;
ALTER TABLE plans DROP COLUMN IF EXISTS extra_user_yearly, DROP COLUMN IF EXISTS extra_user_monthly;
