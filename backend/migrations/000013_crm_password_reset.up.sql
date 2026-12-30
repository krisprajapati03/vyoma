-- "Forgot password" for CRM staff. Only the hash of the emailed token is stored.
CREATE TABLE crm.password_resets (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES crm.users(id) ON DELETE CASCADE,
    token_hash  text   NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_resets_user_idx ON crm.password_resets(user_id);
