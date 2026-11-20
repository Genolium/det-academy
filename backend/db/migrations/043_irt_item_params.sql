-- Wave 3A: 2PL IRT item parameters, exposure telemetry, and session theta SE

ALTER TABLE questions
    ADD COLUMN IF NOT EXISTS irt_b DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS irt_a DOUBLE PRECISION DEFAULT 1.2,
    ADD COLUMN IF NOT EXISTS exposure_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS correct_count INT NOT NULL DEFAULT 0;

UPDATE questions
SET irt_b = CASE difficulty_band
    WHEN 'A2' THEN -1.8
    WHEN 'B1' THEN -0.6
    WHEN 'B2' THEN 0.5
    WHEN 'C1' THEN 1.6
    WHEN 'C2' THEN 2.4
    ELSE 0.0
END
WHERE irt_b IS NULL;

ALTER TABLE test_sessions
    ADD COLUMN IF NOT EXISTS theta_se DOUBLE PRECISION NOT NULL DEFAULT 1.0;
