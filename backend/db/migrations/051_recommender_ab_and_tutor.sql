-- 051: Online 50/50 A/B experiment assignment, recommendation click tracking, and Personal AI Tutor support

ALTER TABLE recommendation_logs
    ADD COLUMN IF NOT EXISTS experiment_group VARCHAR(32) NOT NULL DEFAULT 'treatment_ml';

CREATE INDEX IF NOT EXISTS idx_recommendation_logs_group_created
    ON recommendation_logs(experiment_group, created_at DESC);

CREATE TABLE IF NOT EXISTS recommendation_clicks (
    id UUID PRIMARY KEY,
    recommendation_log_id UUID NOT NULL REFERENCES recommendation_logs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    question_id VARCHAR(100) NOT NULL,
    rank INTEGER NOT NULL DEFAULT 1,
    clicked_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (recommendation_log_id, question_id)
);

CREATE INDEX IF NOT EXISTS idx_recommendation_clicks_user_time
    ON recommendation_clicks(user_id, clicked_at DESC);
