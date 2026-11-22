-- Revoke public Directus read access from the questions collection so
-- answer keys (correct_answers) cannot be queried through the CMS public role.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'directus_permissions') THEN
        DELETE FROM directus_permissions
        WHERE collection = 'questions'
          AND action = 'read'
          AND policy = 'abf8a154-5b1c-4a46-ac9c-7300570f4f17';
    END IF;
END $$;
