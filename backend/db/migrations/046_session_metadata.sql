-- Wave 3E: Session device metadata on refresh_tokens for Privacy Center

ALTER TABLE refresh_tokens
    ADD COLUMN IF NOT EXISTS user_agent TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ip_prefix VARCHAR(64) NOT NULL DEFAULT '';
