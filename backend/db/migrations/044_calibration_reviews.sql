-- Wave 3B: Dual-skill expert calibration reviews for Speaking & Writing

CREATE TABLE IF NOT EXISTS calibration_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    evaluation_id UUID NOT NULL REFERENCES evaluations(id) ON DELETE CASCADE,
    reviewer_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill VARCHAR(20) NOT NULL CHECK (skill IN ('speaking', 'writing')),
    rubric_score INT NOT NULL CHECK (rubric_score BETWEEN 0 AND 5),
    notes TEXT NOT NULL DEFAULT '',
    is_adjudication BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (evaluation_id, reviewer_id)
);

CREATE INDEX IF NOT EXISTS idx_calibration_reviews_eval
    ON calibration_reviews(evaluation_id);
CREATE INDEX IF NOT EXISTS idx_calibration_reviews_skill_created
    ON calibration_reviews(skill, created_at DESC);
