-- Wave 3F: Persisted user university shortlist

CREATE TABLE IF NOT EXISTS user_shortlist (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    institution_id VARCHAR(120) NOT NULL,
    institution_name VARCHAR(255) NOT NULL DEFAULT '',
    country VARCHAR(100) NOT NULL DEFAULT '',
    min_score INT NOT NULL DEFAULT 0,
    requirement_source TEXT NOT NULL DEFAULT '',
    requirement_checked_at VARCHAR(32) NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, institution_id)
);

CREATE INDEX IF NOT EXISTS idx_user_shortlist_user_created
    ON user_shortlist(user_id, created_at DESC);
