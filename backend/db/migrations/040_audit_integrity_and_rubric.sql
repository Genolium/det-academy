-- Persist continuous IRT ability (theta), structured speaking rubric, and next_action.
-- Also backfill question_responses.created_at and enforce unique active evaluation jobs.

ALTER TABLE test_sessions
    ADD COLUMN IF NOT EXISTS theta DOUBLE PRECISION NOT NULL DEFAULT 0.0;

ALTER TABLE evaluations
    ADD COLUMN IF NOT EXISTS rubric JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS next_action TEXT NOT NULL DEFAULT '';

UPDATE question_responses qr
SET created_at = COALESCE(ts.created_at, NOW())
FROM test_sessions ts
WHERE qr.session_id = ts.id
  AND qr.created_at IS NULL;

UPDATE question_responses
SET created_at = NOW()
WHERE created_at IS NULL;

ALTER TABLE question_responses
    ALTER COLUMN created_at SET DEFAULT NOW();

DELETE FROM evaluation_jobs j
USING evaluation_jobs d
WHERE j.ctid < d.ctid
  AND j.evaluation_id = d.evaluation_id
  AND j.status IN ('queued', 'processing', 'retryable_failed')
  AND d.status IN ('queued', 'processing', 'retryable_failed');

CREATE UNIQUE INDEX IF NOT EXISTS idx_evaluation_jobs_active_eval
    ON evaluation_jobs(evaluation_id)
    WHERE status IN ('queued', 'processing', 'retryable_failed')
      AND evaluation_id IS NOT NULL;
