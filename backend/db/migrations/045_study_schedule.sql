-- Wave 3C: Per-weekday study schedule & timezone on user_goals

ALTER TABLE user_goals
    ADD COLUMN IF NOT EXISTS timezone VARCHAR(64) NOT NULL DEFAULT 'UTC',
    ADD COLUMN IF NOT EXISTS weekday_minutes JSONB NOT NULL DEFAULT '{}'::jsonb;
