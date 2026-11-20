-- Wave 1B schema integrity, backfill, deduplication, and FK hardening.

-- 1. Backfill Go zero-time (0001-01-01) and NULL created_at in question_responses.
UPDATE question_responses qr
SET created_at = CASE
    WHEN ts.created_at IS NOT NULL AND ts.created_at >= '1900-01-01'::timestamptz THEN ts.created_at
    ELSE NOW()
END
FROM test_sessions ts
WHERE qr.session_id = ts.id
  AND (qr.created_at IS NULL OR qr.created_at < '1900-01-01'::timestamptz);

UPDATE question_responses
SET created_at = NOW()
WHERE created_at IS NULL OR created_at < '1900-01-01'::timestamptz;

ALTER TABLE question_responses
    ALTER COLUMN created_at SET DEFAULT NOW();

-- 2. Deduplicate evaluations per (session_id, question_id) before ensuring unique index.
WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY session_id, question_id
               ORDER BY
                   CASE
                       WHEN status = 'COMPLETED' THEN 0
                       WHEN status IN ('EMPTY', 'INSUFFICIENT') THEN 1
                       WHEN status = 'PENDING' THEN 2
                       ELSE 3
                   END ASC,
                   created_at DESC,
                   id DESC
           ) AS rn
    FROM evaluations
)
DELETE FROM evaluations e
USING ranked r
WHERE e.id = r.id
  AND r.rn > 1;

CREATE UNIQUE INDEX IF NOT EXISTS idx_evaluations_session_question
    ON evaluations (session_id, question_id);

-- 3. Change practice_assignments.question_id FK from ON DELETE CASCADE to ON DELETE RESTRICT
--    so retracted questions cannot wipe out assignment audit history.
DO $$
DECLARE
    fk_name text;
BEGIN
    SELECT c.conname INTO fk_name
    FROM pg_constraint c
    JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
    WHERE c.conrelid = 'practice_assignments'::regclass
      AND c.contype = 'f'
      AND c.confrelid = 'questions'::regclass
      AND a.attname = 'question_id'
    LIMIT 1;

    IF fk_name IS NOT NULL AND fk_name <> 'fk_practice_assignments_question' THEN
        EXECUTE format('ALTER TABLE practice_assignments DROP CONSTRAINT %I', fk_name);
        fk_name := NULL;
    END IF;

    IF fk_name IS NULL THEN
        ALTER TABLE practice_assignments
            ADD CONSTRAINT fk_practice_assignments_question
            FOREIGN KEY (question_id) REFERENCES questions(id) ON DELETE RESTRICT;
    ELSIF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'practice_assignments'::regclass
          AND conname = 'fk_practice_assignments_question'
          AND confdeltype <> 'r'
    ) THEN
        ALTER TABLE practice_assignments DROP CONSTRAINT fk_practice_assignments_question;
        ALTER TABLE practice_assignments
            ADD CONSTRAINT fk_practice_assignments_question
            FOREIGN KEY (question_id) REFERENCES questions(id) ON DELETE RESTRICT;
    END IF;
END $$;

-- 4. Align practice_assignments.attempt_id type (UUID) and enforce bidirectional SET NULL FKs.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = current_schema()
          AND table_name = 'practice_assignments'
          AND column_name = 'attempt_id'
          AND data_type <> 'uuid'
    ) THEN
        UPDATE practice_assignments
        SET attempt_id = NULL
        WHERE attempt_id IS NOT NULL
          AND attempt_id !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$';

        ALTER TABLE practice_assignments
            ALTER COLUMN attempt_id TYPE UUID USING NULLIF(attempt_id, '')::uuid;
    END IF;
END $$;

UPDATE practice_assignments pa
SET attempt_id = NULL
WHERE pa.attempt_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM practice_attempts att WHERE att.id = pa.attempt_id);

UPDATE practice_attempts att
SET assignment_id = NULL
WHERE att.assignment_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM practice_assignments pa WHERE pa.id = att.assignment_id);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'practice_assignments'::regclass
          AND conname = 'fk_practice_assignments_attempt'
    ) THEN
        ALTER TABLE practice_assignments
            ADD CONSTRAINT fk_practice_assignments_attempt
            FOREIGN KEY (attempt_id) REFERENCES practice_attempts(id) ON DELETE SET NULL;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'practice_attempts'::regclass
          AND conname = 'fk_practice_attempts_assignment'
    ) THEN
        ALTER TABLE practice_attempts
            ADD CONSTRAINT fk_practice_attempts_assignment
            FOREIGN KEY (assignment_id) REFERENCES practice_assignments(id) ON DELETE SET NULL;
    END IF;
END $$;

-- 5. Sync theory_lessons default version with migration 039.
ALTER TABLE theory_lessons
    ALTER COLUMN version SET DEFAULT '2026.3';
