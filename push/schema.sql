-- Kampanile reference schema: one row per browser that turned
-- notifications on. Copy it into your own migrations and adapt it.
--
-- The endpoint is the push service URL the browser gave; p256dh and auth
-- are its encryption keys. When Send reports Gone (the push service said
-- 404 or 410), delete the row. Cap the devices one person may have (Agora
-- used 20).
CREATE TABLE push_subscriptions (
    id              bigserial PRIMARY KEY,
    -- Your user id. Add REFERENCES your_users(id) ON DELETE CASCADE.
    subscriber_id   text NOT NULL,
    endpoint        text NOT NULL UNIQUE,
    p256dh          text NOT NULL,
    auth            text NOT NULL,
    user_agent      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_success_at timestamptz
);
CREATE INDEX push_subscriptions_subscriber ON push_subscriptions (subscriber_id);
