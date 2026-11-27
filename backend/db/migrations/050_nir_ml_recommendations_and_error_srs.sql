-- NIR / VKR Wave: Error Notebook SM-2 Spaced Repetition + ML Exercise Recommendation Logs

ALTER TABLE user_errors
    ADD COLUMN IF NOT EXISTS question_id VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS skill VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS interval_days INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS easiness_factor DOUBLE PRECISION NOT NULL DEFAULT 2.5,
    ADD COLUMN IF NOT EXISTS next_review_at TIMESTAMP WITH TIME ZONE;

CREATE INDEX IF NOT EXISTS idx_user_errors_user_due
    ON user_errors(user_id, mastered, next_review_at);

CREATE TABLE IF NOT EXISTS recommendation_logs (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    mode VARCHAR(32) NOT NULL,
    algorithm_version VARCHAR(64) NOT NULL,
    fallback_reason TEXT NOT NULL DEFAULT '',
    features_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    recommended_items JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_recommendation_logs_user_created
    ON recommendation_logs(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS recommendation_outcomes (
    id UUID PRIMARY KEY,
    recommendation_log_id UUID NOT NULL REFERENCES recommendation_logs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    question_id VARCHAR(100) NOT NULL,
    is_correct BOOLEAN NOT NULL DEFAULT FALSE,
    score DOUBLE PRECISION NOT NULL DEFAULT 0,
    completed_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (recommendation_log_id, question_id)
);

CREATE INDEX IF NOT EXISTS idx_recommendation_outcomes_user
    ON recommendation_outcomes(user_id, completed_at DESC);
