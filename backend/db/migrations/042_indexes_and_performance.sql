-- Wave 2 performance indexes and janitor support.

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_expires
    ON refresh_tokens(expires_at);

CREATE INDEX IF NOT EXISTS idx_test_sessions_user_status_completed
    ON test_sessions(user_id, status, completed_at DESC)
    WHERE status = 'COMPLETED';

CREATE INDEX IF NOT EXISTS idx_user_errors_user_created
    ON user_errors(user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_practice_assignments_expiry
    ON practice_assignments(created_at)
    WHERE consumed_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_password_reset_expires
    ON password_reset_tokens(expires_at);
