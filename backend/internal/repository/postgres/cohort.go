package postgres

import (
	"context"
	"database/sql"
	"det-academy-backend/internal/models"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type CohortRepo struct{ db *sql.DB }

func (r *CohortRepo) CreateCohort(ctx context.Context, cohort *models.Cohort) error {
	if cohort.ID == "" {
		cohort.ID = uuid.NewString()
	}
	if cohort.CreatedAt.IsZero() {
		cohort.CreatedAt = time.Now().UTC()
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO cohorts (id, teacher_id, name, join_code, description, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, cohort.ID, cohort.TeacherID, cohort.Name, cohort.JoinCode, cohort.Description, cohort.CreatedAt)
	return err
}

func (r *CohortRepo) ListCohortsByTeacher(ctx context.Context, teacherID string) ([]models.CohortSummary, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT
			c.id,
			c.teacher_id,
			c.name,
			c.join_code,
			c.description,
			c.created_at,
			(SELECT COUNT(*) FROM cohort_members cm WHERE cm.cohort_id = c.id) AS student_count,
			(
				SELECT COUNT(DISTINCT cm.student_id)
				FROM cohort_members cm
				JOIN user_activity ua ON ua.user_id = cm.student_id
				WHERE cm.cohort_id = c.id
				  AND ua.activity_date >= (NOW() AT TIME ZONE 'UTC')::date - 7
			) AS active_week_count,
			(SELECT COUNT(*) FROM cohort_assignments ca WHERE ca.cohort_id = c.id) AS assignment_count,
			(
				SELECT ROUND(AVG(latest.overall_score))::INT
				FROM (
					SELECT DISTINCT ON (ts.user_id) ts.user_id, ts.overall_score
					FROM cohort_members cm
					JOIN test_sessions ts ON ts.user_id = cm.student_id
					WHERE cm.cohort_id = c.id
					  AND ts.status = 'COMPLETED'
					  AND ts.overall_score IS NOT NULL
					ORDER BY ts.user_id, COALESCE(ts.completed_at, ts.created_at) DESC
				) latest
			) AS average_score
		FROM cohorts c
		WHERE c.teacher_id = $1
		ORDER BY c.created_at DESC
	`, teacherID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []models.CohortSummary
	for rows.Next() {
		var item models.CohortSummary
		var avg sql.NullInt64
		if scanErr := rows.Scan(
			&item.ID, &item.TeacherID, &item.Name, &item.JoinCode, &item.Description, &item.CreatedAt,
			&item.StudentCount, &item.ActiveWeekCount, &item.AssignmentCount, &avg,
		); scanErr != nil {
			return nil, scanErr
		}
		if avg.Valid {
			v := int(avg.Int64)
			item.AverageScore = &v
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *CohortRepo) GetCohortByID(ctx context.Context, id string) (*models.Cohort, error) {
	var c models.Cohort
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, teacher_id, name, join_code, description, created_at
		FROM cohorts
		WHERE id = $1
	`, id).Scan(&c.ID, &c.TeacherID, &c.Name, &c.JoinCode, &c.Description, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *CohortRepo) GetCohortByJoinCode(ctx context.Context, joinCode string) (*models.Cohort, error) {
	var c models.Cohort
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, teacher_id, name, join_code, description, created_at
		FROM cohorts
		WHERE UPPER(join_code) = UPPER($1)
	`, strings.TrimSpace(joinCode)).Scan(&c.ID, &c.TeacherID, &c.Name, &c.JoinCode, &c.Description, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *CohortRepo) AddCohortMember(ctx context.Context, cohortID, studentID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO cohort_members (cohort_id, student_id, joined_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (cohort_id, student_id) DO NOTHING
	`, cohortID, studentID)
	return err
}

func (r *CohortRepo) IsStudentInTeacherCohort(ctx context.Context, teacherID, studentID string) (bool, error) {
	var exists bool
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM cohort_members cm
			JOIN cohorts c ON c.id = cm.cohort_id
			WHERE c.teacher_id = $1 AND cm.student_id = $2
		)
	`, teacherID, studentID).Scan(&exists)
	return exists, err
}

func (r *CohortRepo) ListCohortStudents(ctx context.Context, cohortID string) ([]models.CohortStudentProgress, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT
			u.id,
			COALESCE(u.name, ''),
			u.email,
			cm.joined_at,
			(
				SELECT ts.overall_score
				FROM test_sessions ts
				WHERE ts.user_id = u.id AND ts.status = 'COMPLETED' AND ts.overall_score IS NOT NULL
				ORDER BY COALESCE(ts.completed_at, ts.created_at) DESC
				LIMIT 1
			) AS latest_score,
			(
				SELECT COUNT(*)
				FROM test_sessions ts
				WHERE ts.user_id = u.id AND ts.status = 'COMPLETED'
			) AS completed_tests,
			COALESCE((SELECT uss.streak_days FROM user_srs_stats uss WHERE uss.user_id = u.id), 0) AS current_streak,
			(
				SELECT MAX(ua.activity_date)
				FROM user_activity ua
				WHERE ua.user_id = u.id
			) AS last_active_date
		FROM cohort_members cm
		JOIN users u ON u.id = cm.student_id
		WHERE cm.cohort_id = $1
		ORDER BY cm.joined_at DESC
	`, cohortID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	today := time.Now().UTC().Truncate(24 * time.Hour)
	var students []models.CohortStudentProgress
	for rows.Next() {
		var s models.CohortStudentProgress
		var latestScore sql.NullInt64
		var lastActive sql.NullTime
		if scanErr := rows.Scan(
			&s.StudentID, &s.Name, &s.Email, &s.JoinedAt,
			&latestScore, &s.CompletedTests, &s.CurrentStreak, &lastActive,
		); scanErr != nil {
			return nil, scanErr
		}
		if latestScore.Valid {
			v := int(latestScore.Int64)
			s.LatestScore = &v
		}
		if lastActive.Valid {
			days := int(math.Floor(today.Sub(lastActive.Time.UTC().Truncate(24*time.Hour)).Hours() / 24))
			if days < 0 {
				days = 0
			}
			s.DaysSinceActive = days
		} else {
			days := int(math.Floor(today.Sub(s.JoinedAt.UTC().Truncate(24*time.Hour)).Hours() / 24))
			if days < 0 {
				days = 0
			}
			s.DaysSinceActive = days
		}
		s.AtRisk = s.DaysSinceActive >= 7 || s.CompletedTests == 0
		students = append(students, s)
	}
	return students, rows.Err()
}

func (r *CohortRepo) CreateCohortAssignment(ctx context.Context, a *models.CohortAssignment) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO cohort_assignments (id, cohort_id, title, task_type, due_date, instructions, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, a.ID, a.CohortID, a.Title, a.TaskType, a.DueDate, a.Instructions, a.CreatedAt)
	return err
}

func (r *CohortRepo) ListCohortAssignments(ctx context.Context, cohortID string) ([]models.CohortAssignment, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, cohort_id, title, task_type, due_date, instructions, created_at
		FROM cohort_assignments
		WHERE cohort_id = $1
		ORDER BY created_at DESC
	`, cohortID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var assignments []models.CohortAssignment
	for rows.Next() {
		var a models.CohortAssignment
		if scanErr := rows.Scan(&a.ID, &a.CohortID, &a.Title, &a.TaskType, &a.DueDate, &a.Instructions, &a.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		assignments = append(assignments, a)
	}
	return assignments, rows.Err()
}

func (r *CohortRepo) ListCohortEvaluationsForReview(ctx context.Context, cohortID string, limit int) ([]models.TeacherReviewItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT
			e.id,
			e.session_id,
			u.id,
			COALESCE(u.name, u.email),
			e.question_id,
			e.question_type,
			COALESCE(q.content_payload->>'prompt', q.content_payload->>'part1Prompt', ''),
			COALESCE(
				NULLIF(e.transcript, ''),
				NULLIF(qr.user_response->>'text', ''),
				NULLIF(qr.user_response->>'answer', ''),
				NULLIF(qr.user_response->>'part1', ''),
				''
			),
			e.score,
			COALESCE(e.feedback, ''),
			ten.override_score,
			COALESCE(ten.comment, ''),
			e.created_at
		FROM evaluations e
		JOIN test_sessions ts ON ts.id = e.session_id
		JOIN cohort_members cm ON cm.student_id = ts.user_id AND cm.cohort_id = $1
		JOIN cohorts c ON c.id = cm.cohort_id
		JOIN users u ON u.id = ts.user_id
		LEFT JOIN question_responses qr ON qr.id = e.response_id
		LEFT JOIN questions q ON q.id = e.question_id
		LEFT JOIN teacher_evaluation_notes ten ON ten.evaluation_id = e.id AND ten.teacher_id = c.teacher_id
		WHERE e.question_type IN (
			'WRITE_PHOTO', 'INTERACTIVE_WRITING', 'WRITING_SAMPLE',
			'SPEAK_PHOTO', 'READ_THEN_SPEAK', 'INTERACTIVE_SPEAKING', 'SPEAKING_SAMPLE'
		)
		ORDER BY e.created_at DESC
		LIMIT $2
	`, cohortID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.TeacherReviewItem
	for rows.Next() {
		var item models.TeacherReviewItem
		var override sql.NullFloat64
		if scanErr := rows.Scan(
			&item.EvaluationID, &item.SessionID, &item.StudentID, &item.StudentName,
			&item.QuestionID, &item.QuestionType, &item.Prompt, &item.AnswerText,
			&item.AIScore, &item.Feedback, &override, &item.Comment, &item.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if override.Valid {
			v := override.Float64
			item.OverrideScore = &v
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *CohortRepo) GetEvaluationOwner(ctx context.Context, evaluationID string) (string, error) {
	var studentID string
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT ts.user_id
		FROM evaluations e
		JOIN test_sessions ts ON ts.id = e.session_id
		WHERE e.id = $1
	`, evaluationID).Scan(&studentID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return studentID, nil
}

func (r *CohortRepo) UpsertTeacherEvaluationNote(ctx context.Context, note *models.TeacherEvaluationNote) error {
	if note.ID == "" {
		note.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if note.CreatedAt.IsZero() {
		note.CreatedAt = now
	}
	note.UpdatedAt = now
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO teacher_evaluation_notes (id, evaluation_id, teacher_id, override_score, comment, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (evaluation_id, teacher_id) DO UPDATE SET
			override_score = EXCLUDED.override_score,
			comment = EXCLUDED.comment,
			updated_at = NOW()
	`, note.ID, note.EvaluationID, note.TeacherID, note.OverrideScore, note.Comment, note.CreatedAt, note.UpdatedAt)
	return err
}

func (r *CohortRepo) ListStudentCohorts(ctx context.Context, studentID string) ([]models.StudentCohortView, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT c.id, c.teacher_id, c.name, c.join_code, c.description, c.created_at, COALESCE(u.name, u.email)
		FROM cohort_members cm
		JOIN cohorts c ON c.id = cm.cohort_id
		JOIN users u ON u.id = c.teacher_id
		WHERE cm.student_id = $1
		ORDER BY cm.joined_at DESC
	`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var views []models.StudentCohortView
	for rows.Next() {
		var view models.StudentCohortView
		if scanErr := rows.Scan(
			&view.Cohort.ID, &view.Cohort.TeacherID, &view.Cohort.Name, &view.Cohort.JoinCode,
			&view.Cohort.Description, &view.Cohort.CreatedAt, &view.TeacherName,
		); scanErr != nil {
			return nil, scanErr
		}
		views = append(views, view)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(views) == 0 {
		return views, nil
	}

	cohortIDs := make([]string, 0, len(views))
	teacherIDSet := make(map[string]struct{}, len(views))
	teacherIDs := make([]string, 0, len(views))
	for _, v := range views {
		cohortIDs = append(cohortIDs, v.Cohort.ID)
		if _, exists := teacherIDSet[v.Cohort.TeacherID]; !exists {
			teacherIDSet[v.Cohort.TeacherID] = struct{}{}
			teacherIDs = append(teacherIDs, v.Cohort.TeacherID)
		}
	}

	assignRows, assignErr := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, cohort_id, title, task_type, due_date, instructions, created_at
		FROM cohort_assignments
		WHERE cohort_id = ANY($1)
		ORDER BY created_at DESC
	`, pq.Array(cohortIDs))
	if assignErr != nil {
		return nil, assignErr
	}
	assignmentsByCohort := make(map[string][]models.CohortAssignment, len(views))
	for assignRows.Next() {
		var a models.CohortAssignment
		if scanErr := assignRows.Scan(&a.ID, &a.CohortID, &a.Title, &a.TaskType, &a.DueDate, &a.Instructions, &a.CreatedAt); scanErr != nil {
			assignRows.Close()
			return nil, scanErr
		}
		assignmentsByCohort[a.CohortID] = append(assignmentsByCohort[a.CohortID], a)
	}
	if err := assignRows.Err(); err != nil {
		assignRows.Close()
		return nil, err
	}
	assignRows.Close()

	fbRows, fbErr := execer(ctx, r.db).QueryContext(ctx, `
		SELECT
			ten.teacher_id,
			e.id,
			e.session_id,
			ts.user_id,
			COALESCE(stu.name, stu.email),
			e.question_id,
			e.question_type,
			COALESCE(q.content_payload->>'prompt', q.content_payload->>'part1Prompt', ''),
			COALESCE(
				NULLIF(e.transcript, ''),
				NULLIF(qr.user_response->>'text', ''),
				NULLIF(qr.user_response->>'answer', ''),
				''
			),
			e.score,
			COALESCE(e.feedback, ''),
			ten.override_score,
			COALESCE(ten.comment, ''),
			ten.updated_at
		FROM teacher_evaluation_notes ten
		JOIN evaluations e ON e.id = ten.evaluation_id
		JOIN test_sessions ts ON ts.id = e.session_id
		JOIN users stu ON stu.id = ts.user_id
		LEFT JOIN question_responses qr ON qr.id = e.response_id
		LEFT JOIN questions q ON q.id = e.question_id
		WHERE ten.teacher_id = ANY($1) AND ts.user_id = $2
		ORDER BY ten.updated_at DESC
	`, pq.Array(teacherIDs), studentID)
	if fbErr != nil {
		return nil, fbErr
	}
	feedbackByTeacher := make(map[string][]models.TeacherReviewItem, len(teacherIDs))
	for fbRows.Next() {
		var teacherID string
		var item models.TeacherReviewItem
		var override sql.NullFloat64
		if scanErr := fbRows.Scan(
			&teacherID, &item.EvaluationID, &item.SessionID, &item.StudentID, &item.StudentName,
			&item.QuestionID, &item.QuestionType, &item.Prompt, &item.AnswerText,
			&item.AIScore, &item.Feedback, &override, &item.Comment, &item.CreatedAt,
		); scanErr != nil {
			fbRows.Close()
			return nil, scanErr
		}
		if override.Valid {
			v := override.Float64
			item.OverrideScore = &v
		}
		if len(feedbackByTeacher[teacherID]) < 20 {
			feedbackByTeacher[teacherID] = append(feedbackByTeacher[teacherID], item)
		}
	}
	if err := fbRows.Err(); err != nil {
		fbRows.Close()
		return nil, err
	}
	fbRows.Close()

	for i := range views {
		views[i].Assignments = assignmentsByCohort[views[i].Cohort.ID]
		views[i].Feedback = feedbackByTeacher[views[i].Cohort.TeacherID]
	}

	return views, nil
}
