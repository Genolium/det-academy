package postgres

import (
	"context"
	"database/sql"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	_ "github.com/lib/pq"
)

type PostgresStorage struct {
	db                *sql.DB
	users             *UserRepo
	theory            *TheoryRepo
	questions         *QuestionRepo
	sessions          *SessionRepo
	certificates      *CertRepo
	banners           *BannerRepo
	institutions      *InstitutionRepo
	study             *StudyRepo
	vocabulary        *VocabularyRepo
	oauthTransactions *OAuthTransactionRepo
	refreshTokens     *RefreshTokenRepo
	limits            *LimitRepo
	analytics         *AnalyticsRepo
	calibration       *CalibrationRepo
	cohorts           *CohortRepo
	recommendations   *RecommendationRepo
}

func New(dbURL string) (*PostgresStorage, error) {
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		return nil, fmt.Errorf("failed to open postgres: %w", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)

	if err := waitForDatabase(db); err != nil {
		db.Close()
		return nil, err
	}

	s := &PostgresStorage{
		db:                db,
		users:             &UserRepo{db: db},
		theory:            &TheoryRepo{db: db},
		questions:         &QuestionRepo{db: db},
		sessions:          &SessionRepo{db: db},
		certificates:      &CertRepo{db: db},
		banners:           &BannerRepo{db: db},
		institutions:      &InstitutionRepo{db: db},
		study:             &StudyRepo{db: db},
		vocabulary:        &VocabularyRepo{db: db},
		oauthTransactions: &OAuthTransactionRepo{db: db},
		refreshTokens:     &RefreshTokenRepo{db: db},
		limits:            &LimitRepo{db: db},
		analytics:         &AnalyticsRepo{db: db},
		calibration:       &CalibrationRepo{db: db},
		cohorts:           &CohortRepo{db: db},
		recommendations:   &RecommendationRepo{db: db},
	}

	return s, nil
}

// waitForDatabase retries the initial connection. On a fresh deployment the
// backend container can start before PostgreSQL accepts connections, and a
// single failed ping must not take the whole API down.
func waitForDatabase(db *sql.DB) error {
	timeout := 60 * time.Second
	if raw := strings.TrimSpace(os.Getenv("DB_CONNECT_TIMEOUT")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			timeout = parsed
		}
	}

	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := db.PingContext(ctx)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("failed to ping postgres within %s: %w", timeout, lastErr)
}

func (s *PostgresStorage) Users() repository.UserRepository               { return s.users }
func (s *PostgresStorage) Theory() repository.TheoryRepository            { return s.theory }
func (s *PostgresStorage) Questions() repository.QuestionRepository       { return s.questions }
func (s *PostgresStorage) Sessions() repository.TestSessionRepository     { return s.sessions }
func (s *PostgresStorage) Certificates() repository.CertificateRepository { return s.certificates }
func (s *PostgresStorage) Banners() repository.BannerRepository           { return s.banners }
func (s *PostgresStorage) Institutions() repository.InstitutionRepository { return s.institutions }
func (s *PostgresStorage) Study() repository.StudyRepository              { return s.study }
func (s *PostgresStorage) Vocabulary() repository.VocabularyRepository    { return s.vocabulary }
func (s *PostgresStorage) OAuthTransactions() repository.OAuthTransactionRepository {
	return s.oauthTransactions
}

func (s *PostgresStorage) RefreshTokens() repository.RefreshTokenRepository {
	return s.refreshTokens
}
func (s *PostgresStorage) Limits() repository.LimitRepository          { return s.limits }
func (s *PostgresStorage) Calibration() repository.CalibrationRepository { return s.calibration }
func (s *PostgresStorage) Cohorts() repository.CohortRepository         { return s.cohorts }
func (s *PostgresStorage) Ping(ctx context.Context) error     { return s.db.PingContext(ctx) }
func (s *PostgresStorage) Close() error                       { return s.db.Close() }

type dbExecutor interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
}

type txContextKey struct{}

func withTx(ctx context.Context, tx *sql.Tx) context.Context {
	return context.WithValue(ctx, txContextKey{}, tx)
}

func txFromContext(ctx context.Context) *sql.Tx {
	if ctx == nil {
		return nil
	}
	tx, _ := ctx.Value(txContextKey{}).(*sql.Tx)
	return tx
}

func execer(ctx context.Context, db *sql.DB) dbExecutor {
	if tx := txFromContext(ctx); tx != nil {
		return tx
	}
	return db
}

func runInTx(ctx context.Context, db *sql.DB, fn func(ctx context.Context) error) error {
	if txFromContext(ctx) != nil {
		return fn(ctx)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(withTx(ctx, tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func runWithAdvisoryLock(ctx context.Context, db *sql.DB, lockKey string, fn func(ctx context.Context) error) error {
	return runInTx(ctx, db, func(txCtx context.Context) error {
		if _, err := execer(txCtx, db).ExecContext(txCtx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
			return err
		}
		return fn(txCtx)
	})
}

func marshalJSONSlice(v interface{}, emptyLen int) ([]byte, error) {
	if emptyLen == 0 {
		return []byte(`[]`), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || string(b) == "null" {
		return []byte(`[]`), nil
	}
	return b, nil
}

// --- Users ---

type UserRepo struct{ db *sql.DB }

func (r *UserRepo) Create(ctx context.Context, u *models.User) error {
	query := `
		INSERT INTO users (id, email, password_hash, name, role, avatar_url, locale, token_version, email_verified, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	if u.UpdatedAt.IsZero() {
		u.UpdatedAt = u.CreatedAt
	}
	role := u.Role
	if role == "" {
		role = "student"
	}
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	_, err := execer(ctx, r.db).ExecContext(ctx, query, u.ID, u.Email, u.PasswordHash, u.Name, role, u.AvatarURL, u.Locale, u.TokenVersion, u.EmailVerified, u.CreatedAt, u.UpdatedAt)
	return err
}

func (r *UserRepo) GetByID(ctx context.Context, id string) (*models.User, error) {
	query := `
		SELECT id, email, password_hash, name, COALESCE(role, 'student'),
		       COALESCE(avatar_url, ''), COALESCE(locale, 'ru'),
		       token_version, email_verified, email_verification_expires, created_at, updated_at
		FROM users WHERE id = $1
	`
	var u models.User
	err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.AvatarURL, &u.Locale,
		&u.TokenVersion, &u.EmailVerified, &u.EmailVerificationExpires, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	// ORDER BY keeps the lookup deterministic when legacy rows still differ
	// only by letter case and the case-insensitive index could not be built.
	query := `
		SELECT id, email, password_hash, name, COALESCE(role, 'student'),
		       COALESCE(avatar_url, ''), COALESCE(locale, 'ru'),
		       token_version, email_verified, email_verification_expires, created_at, updated_at
		FROM users WHERE LOWER(email) = LOWER($1) ORDER BY created_at ASC, id ASC LIMIT 1
	`
	var u models.User
	err := execer(ctx, r.db).QueryRowContext(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.AvatarURL, &u.Locale,
		&u.TokenVersion, &u.EmailVerified, &u.EmailVerificationExpires, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) Update(ctx context.Context, u *models.User) error {
	query := `UPDATE users SET email = $1, name = $2, avatar_url = $3, locale = $4, email_verified = $5, updated_at = $6 WHERE id = $7`
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.UpdatedAt = time.Now().UTC()
	_, err := execer(ctx, r.db).ExecContext(ctx, query, u.Email, u.Name, u.AvatarURL, u.Locale, u.EmailVerified, u.UpdatedAt, u.ID)
	return err
}

func (r *UserRepo) UpdatePassword(ctx context.Context, id, passwordHash string) error {
	query := `UPDATE users SET password_hash = $1, updated_at = $2, token_version = token_version + 1 WHERE id = $3`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, passwordHash, time.Now().UTC(), id)
	return err
}

func (r *UserRepo) UpdateRole(ctx context.Context, id, role string) error {
	query := `UPDATE users SET role = $1, updated_at = $2, token_version = token_version + 1 WHERE id = $3`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, role, time.Now().UTC(), id)
	return err
}

func (r *UserRepo) IncrementTokenVersion(ctx context.Context, id string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE users SET token_version = token_version + 1, updated_at = NOW() WHERE id = $1`, id)
	return err
}

func (r *UserRepo) SetEmailVerification(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		UPDATE users
		SET email_verification_token_hash = $1, email_verification_expires = $2, updated_at = NOW()
		WHERE id = $3
	`, tokenHash, expiresAt, userID)
	return err
}

func (r *UserRepo) MarkEmailVerified(ctx context.Context, tokenHash string) (*models.User, error) {
	query := `
		UPDATE users
		SET email_verified = TRUE, email_verification_token_hash = '', email_verification_expires = NULL, updated_at = NOW()
		WHERE email_verification_token_hash = $1 AND email_verification_expires > NOW()
		RETURNING id, email, password_hash, name, COALESCE(role, 'student'),
		          COALESCE(avatar_url, ''), COALESCE(locale, 'ru'),
		          token_version, email_verified, email_verification_expires, created_at, updated_at
	`
	var u models.User
	if err := execer(ctx, r.db).QueryRowContext(ctx, query, tokenHash).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.AvatarURL, &u.Locale,
		&u.TokenVersion, &u.EmailVerified, &u.EmailVerificationExpires, &u.CreatedAt, &u.UpdatedAt,
	); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) CreatePasswordReset(ctx context.Context, token *models.PasswordResetToken) error {
	return runInTx(ctx, r.db, func(txCtx context.Context) error {
		db := execer(txCtx, r.db)
		if _, err := db.ExecContext(txCtx, `
			UPDATE password_reset_tokens
			SET used_at = NOW()
			WHERE user_id = $1 AND used_at IS NULL
		`, token.UserID); err != nil {
			return err
		}
		if token.CreatedAt.IsZero() {
			token.CreatedAt = time.Now().UTC()
		}
		_, err := db.ExecContext(txCtx, `
			INSERT INTO password_reset_tokens (token_hash, user_id, expires_at, created_at)
			VALUES ($1, $2, $3, $4)
		`, token.TokenHash, token.UserID, token.ExpiresAt, token.CreatedAt)
		return err
	})
}

func (r *UserRepo) ConsumePasswordReset(ctx context.Context, tokenHash string) (*models.PasswordResetToken, error) {
	var token models.PasswordResetToken
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		UPDATE password_reset_tokens
		SET used_at = NOW()
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING token_hash, user_id, expires_at, used_at, created_at
	`, tokenHash).Scan(&token.TokenHash, &token.UserID, &token.ExpiresAt, &token.UsedAt, &token.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func (r *UserRepo) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM users WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *UserRepo) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return runInTx(ctx, r.db, fn)
}

func (r *UserRepo) WithUserLock(ctx context.Context, userID string, fn func(ctx context.Context) error) error {
	return runWithAdvisoryLock(ctx, r.db, "user:"+userID, fn)
}

func (r *UserRepo) CountByRoles(ctx context.Context, roles []string) (int, error) {
	if len(roles) == 0 {
		return 0, nil
	}
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ANY($1)`, pq.Array(roles)).Scan(&count)
	return count, err
}

func (r *UserRepo) GetSocialAccounts(ctx context.Context, userID string) ([]models.SocialAccount, error) {
	query := `SELECT id, user_id, provider, provider_user_id, COALESCE(email, ''), created_at FROM user_social_accounts WHERE user_id = $1 ORDER BY created_at ASC`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []models.SocialAccount
	for rows.Next() {
		var sa models.SocialAccount
		if err := rows.Scan(&sa.ID, &sa.UserID, &sa.Provider, &sa.ProviderUserID, &sa.Email, &sa.CreatedAt); err != nil {
			return nil, err
		}
		accounts = append(accounts, sa)
	}
	return accounts, rows.Err()
}

func (r *UserRepo) GetSocialAccountByProviderUID(ctx context.Context, provider, providerUID string) (*models.SocialAccount, error) {
	query := `SELECT id, user_id, provider, provider_user_id, COALESCE(email, ''), created_at FROM user_social_accounts WHERE provider = $1 AND provider_user_id = $2`
	var sa models.SocialAccount
	err := execer(ctx, r.db).QueryRowContext(ctx, query, provider, providerUID).Scan(&sa.ID, &sa.UserID, &sa.Provider, &sa.ProviderUserID, &sa.Email, &sa.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &sa, nil
}

func (r *UserRepo) LinkSocialAccount(ctx context.Context, sa *models.SocialAccount) error {
	if sa.ID == "" {
		sa.ID = uuid.New().String()
	}
	if sa.CreatedAt.IsZero() {
		sa.CreatedAt = time.Now().UTC()
	}

	// Do not delete another user's identity link; uq_provider_user_id enforces exclusive ownership.
	query := `INSERT INTO user_social_accounts (id, user_id, provider, provider_user_id, email, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, provider) DO UPDATE SET 
			provider_user_id = EXCLUDED.provider_user_id, 
			email = CASE WHEN EXCLUDED.email != '' THEN EXCLUDED.email ELSE user_social_accounts.email END,
			created_at = EXCLUDED.created_at`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, sa.ID, sa.UserID, sa.Provider, sa.ProviderUserID, sa.Email, sa.CreatedAt)
	return err
}

func (r *UserRepo) UnlinkSocialAccount(ctx context.Context, userID, provider string) error {
	query := `DELETE FROM user_social_accounts WHERE user_id = $1 AND provider = $2`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, provider)
	return err
}

func (r *UserRepo) ListAll(ctx context.Context, page, limit int, search, role string) ([]models.User, int, error) {
	var users []models.User
	whereClauses := []string{"1=1"}
	var args []interface{}
	argIdx := 1

	if role != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("role = $%d", argIdx))
		args = append(args, role)
		argIdx++
	}

	if search != "" {
		searchLike := "%" + escapeLike(strings.ToLower(search)) + "%"
		whereClauses = append(whereClauses, fmt.Sprintf(`(LOWER(name) LIKE $%d ESCAPE '\' OR LOWER(email) LIKE $%d ESCAPE '\')`, argIdx, argIdx))
		args = append(args, searchLike)
		argIdx++
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM users WHERE %s", whereSQL)
	var total int
	if err := execer(ctx, r.db).QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	} else if page > 10000 {
		page = 10000
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	query := fmt.Sprintf(`
		SELECT id, email, password_hash, name, COALESCE(role, 'student'),
		       COALESCE(avatar_url, ''), COALESCE(locale, 'ru'),
		       token_version, email_verified, email_verification_expires, created_at, updated_at
		FROM users WHERE %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d
	`, whereSQL, argIdx, argIdx+1)
	args = append(args, limit, (page-1)*limit)
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.AvatarURL, &u.Locale, &u.TokenVersion, &u.EmailVerified, &u.EmailVerificationExpires, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, 0, err
		}
		users = append(users, u)
	}

	return users, total, rows.Err()
}

// --- Theory ---

type TheoryRepo struct{ db *sql.DB }

func (r *TheoryRepo) GetUserProgress(ctx context.Context, userID string) ([]string, error) {
	query := `SELECT lesson_slug FROM theory_progress WHERE user_id = $1 AND is_completed = true`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lessons []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		lessons = append(lessons, slug)
	}
	return lessons, rows.Err()
}

func (r *TheoryRepo) ToggleProgress(ctx context.Context, userID, lessonSlug string) (bool, error) {
	query := `
		INSERT INTO theory_progress (user_id, lesson_slug, is_completed, updated_at)
		VALUES ($1, $2, true, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, lesson_slug)
		DO UPDATE SET is_completed = NOT theory_progress.is_completed, updated_at = CURRENT_TIMESTAMP
		RETURNING is_completed
	`
	var isCompleted bool
	err := execer(ctx, r.db).QueryRowContext(ctx, query, userID, lessonSlug).Scan(&isCompleted)
	return isCompleted, err
}

func (r *TheoryRepo) SetProgress(ctx context.Context, userID, lessonSlug string, completed bool) error {
	query := `
		INSERT INTO theory_progress (user_id, lesson_slug, is_completed, updated_at)
		VALUES ($1, $2, $3, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, lesson_slug)
		DO UPDATE SET is_completed = $3, updated_at = CURRENT_TIMESTAMP
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, lessonSlug, completed)
	return err
}

// --- Questions ---

type QuestionRepo struct{ db *sql.DB }

func scanQuestion(scanner interface {
	Scan(dest ...interface{}) error
}) (models.Question, error) {
	var q models.Question
	var payloadBytes, correctBytes []byte
	var irtB, irtA sql.NullFloat64
	if err := scanner.Scan(&q.ID, &q.Type, &q.DifficultyBand, &payloadBytes, &correctBytes, &q.TimeLimitSec, &q.IsActive, &irtB, &irtA, &q.ExposureCount, &q.CorrectCount, &q.CreatedAt); err != nil {
		return q, err
	}
	q.ContentPayload = payloadBytes
	q.CorrectAnswers = correctBytes
	if irtB.Valid {
		v := irtB.Float64
		q.IrtB = &v
	}
	if irtA.Valid {
		v := irtA.Float64
		q.IrtA = &v
	}
	return q, nil
}

func (r *QuestionRepo) ListByTypeAndDifficulty(ctx context.Context, qType, difficultyBand string) ([]models.Question, error) {
	query := `SELECT id, type, difficulty_band, content_payload, correct_answers, time_limit_sec, is_active, irt_b, irt_a, exposure_count, correct_count, created_at FROM questions WHERE is_active = true`
	var args []interface{}
	idx := 1

	if qType != "" {
		query += fmt.Sprintf(" AND type = $%d", idx)
		args = append(args, qType)
		idx++
	}
	if difficultyBand != "" {
		query += fmt.Sprintf(" AND difficulty_band = $%d", idx)
		args = append(args, difficultyBand)
	}
	query += " ORDER BY id"

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var questions []models.Question
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		questions = append(questions, q)
	}
	return questions, rows.Err()
}

func (r *QuestionRepo) GetByID(ctx context.Context, id string) (*models.Question, error) {
	query := `SELECT id, type, difficulty_band, content_payload, correct_answers, time_limit_sec, is_active, irt_b, irt_a, exposure_count, correct_count, created_at FROM questions WHERE id = $1`
	q, err := scanQuestion(execer(ctx, r.db).QueryRowContext(ctx, query, id))
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (r *QuestionRepo) ListAllActive(ctx context.Context) ([]models.Question, error) {
	query := `SELECT id, type, difficulty_band, content_payload, correct_answers, time_limit_sec, is_active, irt_b, irt_a, exposure_count, correct_count, created_at FROM questions ORDER BY created_at DESC`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var questions []models.Question
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		questions = append(questions, q)
	}
	return questions, rows.Err()
}

func (r *QuestionRepo) Create(ctx context.Context, q *models.Question) error {
	if q.CreatedAt.IsZero() {
		q.CreatedAt = time.Now().UTC()
	}
	query := `INSERT INTO questions (id, type, difficulty_band, content_payload, correct_answers, time_limit_sec, is_active, irt_b, irt_a, exposure_count, correct_count, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, q.ID, q.Type, q.DifficultyBand, q.ContentPayload, q.CorrectAnswers, q.TimeLimitSec, q.IsActive, q.IrtB, q.IrtA, q.ExposureCount, q.CorrectCount, q.CreatedAt)
	return err
}

func (r *QuestionRepo) RecordItemOutcome(ctx context.Context, id string, correct bool, candidateTheta float64) error {
	inc := 0
	if correct {
		inc = 1
	}
	// Smoothly nudge empirical b once exposure_count reaches calibration threshold (>= 20)
	query := `
		UPDATE questions
		SET exposure_count = exposure_count + 1,
		    correct_count = correct_count + $2,
		    irt_b = CASE
		        WHEN exposure_count + 1 >= 20 THEN
		            GREATEST(-2.8, LEAST(2.8,
		                0.9 * COALESCE(irt_b, 0.0) + 0.1 * GREATEST(-2.8, LEAST(2.8,
		                    $3 - LN(
		                        GREATEST(0.05, LEAST(0.95, (correct_count + $2)::double precision / (exposure_count + 1)::double precision))
		                        / (1.0 - GREATEST(0.05, LEAST(0.95, (correct_count + $2)::double precision / (exposure_count + 1)::double precision)))
		                    ) / (1.702 * GREATEST(0.4, COALESCE(irt_a, 1.2)))
		                ))
		            ))
		        ELSE irt_b
		    END
		WHERE id = $1
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id, inc, candidateTheta)
	return err
}

func (r *QuestionRepo) SetActive(ctx context.Context, id string, active bool) error {
	result, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE questions SET is_active = $2 WHERE id = $1`, id, active)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("question %s not found", id)
	}
	return nil
}

func (r *QuestionRepo) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM questions WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *QuestionRepo) Count(ctx context.Context) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT COUNT(*) FROM questions`).Scan(&count)
	return count, err
}

// --- Test Sessions ---

type SessionRepo struct{ db *sql.DB }

func (r *SessionRepo) Create(ctx context.Context, s *models.TestSession) error {
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO test_sessions (
			id, user_id, candidate_name, status, current_stage, stage_name, difficulty_level, theta, theta_se,
			mode, reading_score, listening_score, writing_score, speaking_score,
			deadline_at, blueprint_version, scoring_version, content_snapshot, created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
	`
	bpVersion := s.BlueprintVersion
	if bpVersion == "" {
		bpVersion = "2026.1"
	}
	scVersion := s.ScoringVersion
	if scVersion == "" {
		scVersion = "irt-2pl-v2"
	}
	snapshot := s.ContentSnapshot
	if len(snapshot) == 0 {
		snapshot = []byte(`{}`)
	}
	thetaSE := s.ThetaSE
	if thetaSE <= 0 {
		thetaSE = 1.0
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		s.ID, s.UserID, s.CandidateName, s.Status, s.CurrentStage, s.StageName, s.DifficultyLevel, s.Theta, thetaSE,
		envOrDefaultMode(s.Mode), s.ReadingScore, s.ListeningScore, s.WritingScore, s.SpeakingScore,
		s.DeadlineAt, bpVersion, scVersion, snapshot, s.CreatedAt,
	)
	return err
}

func (r *SessionRepo) GetByID(ctx context.Context, id string) (*models.TestSession, error) {
	query := `
		SELECT id, user_id, candidate_name, status, current_stage, stage_name, difficulty_level, COALESCE(theta, 0.0), COALESCE(theta_se, 1.0),
		       COALESCE(mode, 'full'),
		       COALESCE(blueprint_version, '2026.1'),
		       COALESCE(scoring_version, 'irt-2pl-v2'),
		       COALESCE(content_snapshot, '{}'::jsonb),
		       overall_score, reading_score, listening_score, writing_score, speaking_score,
		       literacy_score, comprehension_score, production_score, conversation_score,
		       deadline_at, created_at, completed_at
		FROM test_sessions WHERE id = $1
	`
	var s models.TestSession
	var snapshotBytes []byte
	err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&s.ID, &s.UserID, &s.CandidateName, &s.Status, &s.CurrentStage, &s.StageName, &s.DifficultyLevel, &s.Theta, &s.ThetaSE,
		&s.Mode, &s.BlueprintVersion, &s.ScoringVersion, &snapshotBytes,
		&s.OverallScore, &s.ReadingScore, &s.ListeningScore, &s.WritingScore, &s.SpeakingScore,
		&s.LiteracyScore, &s.ComprehensionScore, &s.ProductionScore, &s.ConversationScore,
		&s.DeadlineAt, &s.CreatedAt, &s.CompletedAt,
	)
	if err != nil {
		return nil, err
	}
	s.ContentSnapshot = snapshotBytes
	return &s, nil
}

func (r *SessionRepo) Update(ctx context.Context, s *models.TestSession) error {
	query := `
		UPDATE test_sessions
		SET status = $1, current_stage = $2, stage_name = $3, difficulty_level = $4, theta = $5, theta_se = $6,
		    overall_score = $7, reading_score = $8, listening_score = $9, writing_score = $10, speaking_score = $11,
		    literacy_score = $12, comprehension_score = $13, production_score = $14, conversation_score = $15,
		    deadline_at = $16, content_snapshot = $17, completed_at = $18
		WHERE id = $19
	`
	snapshot := s.ContentSnapshot
	if len(snapshot) == 0 {
		snapshot = []byte(`{}`)
	}
	thetaSE := s.ThetaSE
	if thetaSE <= 0 {
		thetaSE = 1.0
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		s.Status, s.CurrentStage, s.StageName, s.DifficultyLevel, s.Theta, thetaSE,
		s.OverallScore, s.ReadingScore, s.ListeningScore, s.WritingScore, s.SpeakingScore,
		s.LiteracyScore, s.ComprehensionScore, s.ProductionScore, s.ConversationScore,
		s.DeadlineAt, snapshot, s.CompletedAt, s.ID,
	)
	return err
}

func (r *SessionRepo) AssignQuestions(ctx context.Context, assignments []models.SessionQuestion) error {
	if len(assignments) == 0 {
		return nil
	}
	query := `
		INSERT INTO session_questions (session_id, question_id, stage_name, position, issued_at, deadline_at, question_snapshot)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (session_id, question_id) DO UPDATE SET
			question_snapshot = CASE WHEN EXCLUDED.question_snapshot != '{}'::jsonb THEN EXCLUDED.question_snapshot ELSE session_questions.question_snapshot END
	`
	db := execer(ctx, r.db)
	for _, assignment := range assignments {
		snapshot := assignment.QuestionSnapshot
		if len(snapshot) == 0 {
			snapshot = []byte(`{}`)
		}
		if _, err := db.ExecContext(ctx, query,
			assignment.SessionID, assignment.QuestionID, assignment.StageName,
			assignment.Position, assignment.IssuedAt, assignment.DeadlineAt, snapshot,
		); err != nil {
			return err
		}
	}
	return nil
}

func (r *SessionRepo) GetAssignedQuestions(ctx context.Context, sessionID, stageName string) ([]models.SessionQuestion, error) {
	query := `
		SELECT session_id, question_id, stage_name, position, issued_at, deadline_at, COALESCE(question_snapshot, '{}'::jsonb)
		FROM session_questions
		WHERE session_id = $1
	`
	args := []interface{}{sessionID}
	if stageName != "" {
		query += " AND stage_name = $2"
		args = append(args, stageName)
	}
	query += " ORDER BY position ASC, question_id ASC"

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assignments := []models.SessionQuestion{}
	for rows.Next() {
		var assignment models.SessionQuestion
		var snapshotBytes []byte
		if err := rows.Scan(&assignment.SessionID, &assignment.QuestionID, &assignment.StageName,
			&assignment.Position, &assignment.IssuedAt, &assignment.DeadlineAt, &snapshotBytes); err != nil {
			return nil, err
		}
		assignment.QuestionSnapshot = snapshotBytes
		assignments = append(assignments, assignment)
	}
	return assignments, rows.Err()
}

func (r *SessionRepo) GetAllAssignedQuestions(ctx context.Context, sessionID string) ([]models.SessionQuestion, error) {
	return r.GetAssignedQuestions(ctx, sessionID, "")
}

func (r *SessionRepo) GetAssignedQuestion(ctx context.Context, sessionID, questionID string) (*models.SessionQuestion, error) {
	query := `
		SELECT session_id, question_id, stage_name, position, issued_at, deadline_at,
		       COALESCE(question_snapshot, '{}'::jsonb)
		FROM session_questions
		WHERE session_id = $1 AND question_id = $2
	`
	var assignment models.SessionQuestion
	if err := execer(ctx, r.db).QueryRowContext(ctx, query, sessionID, questionID).Scan(
		&assignment.SessionID, &assignment.QuestionID, &assignment.StageName,
		&assignment.Position, &assignment.IssuedAt, &assignment.DeadlineAt,
		&assignment.QuestionSnapshot,
	); err != nil {
		return nil, err
	}
	return &assignment, nil
}

func (r *SessionRepo) RecordEvent(ctx context.Context, event *models.SessionEvent) error {
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO session_events (id, session_id, event_type, stage_name, question_id, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	payload := event.Payload
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, query, event.ID, event.SessionID, event.EventType, event.StageName, event.QuestionID, payload, event.CreatedAt)
	return err
}

func (r *SessionRepo) GetSessionEvents(ctx context.Context, sessionID string) ([]models.SessionEvent, error) {
	query := `
		SELECT id, session_id, event_type, stage_name, COALESCE(question_id, ''), payload, created_at
		FROM session_events
		WHERE session_id = $1
		ORDER BY created_at ASC
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []models.SessionEvent{}
	for rows.Next() {
		var event models.SessionEvent
		var payload []byte
		if err := rows.Scan(&event.ID, &event.SessionID, &event.EventType, &event.StageName, &event.QuestionID, &payload, &event.CreatedAt); err != nil {
			return nil, err
		}
		event.Payload = payload
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *SessionRepo) WithSessionLock(ctx context.Context, sessionID string, fn func(ctx context.Context) error) error {
	return runWithAdvisoryLock(ctx, r.db, "session:"+sessionID, fn)
}

func (r *SessionRepo) WithUserLock(ctx context.Context, userID string, fn func(ctx context.Context) error) error {
	return runWithAdvisoryLock(ctx, r.db, "user:"+userID, fn)
}

func (r *SessionRepo) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return runInTx(ctx, r.db, fn)
}

func (r *SessionRepo) RecordResponse(ctx context.Context, resp *models.QuestionResponse) error {
	if resp.CreatedAt.IsZero() {
		resp.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO question_responses (id, session_id, question_id, user_response, is_correct, raw_score, time_spent_sec, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (session_id, question_id) DO UPDATE SET
			user_response = EXCLUDED.user_response,
			is_correct = EXCLUDED.is_correct,
			raw_score = EXCLUDED.raw_score,
			time_spent_sec = EXCLUDED.time_spent_sec
		RETURNING id
	`
	return execer(ctx, r.db).QueryRowContext(
		ctx, query,
		resp.ID, resp.SessionID, resp.QuestionID, resp.UserResponse, resp.IsCorrect, resp.RawScore, resp.TimeSpentSec, resp.CreatedAt,
	).Scan(&resp.ID)
}

func (r *SessionRepo) UpdateResponseScore(ctx context.Context, sessionID, questionID string, rawScore float64, isCorrect bool) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		UPDATE question_responses SET raw_score = $1, is_correct = $2
		WHERE session_id = $3 AND question_id = $4
	`, rawScore, isCorrect, sessionID, questionID)
	return err
}

func (r *SessionRepo) GetSessionResponses(ctx context.Context, sessionID string) ([]models.QuestionResponse, error) {
	query := `SELECT id, session_id, question_id, user_response, is_correct, raw_score, time_spent_sec, created_at FROM question_responses WHERE session_id = $1`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var responses []models.QuestionResponse
	for rows.Next() {
		var q models.QuestionResponse
		var respBytes []byte
		if err := rows.Scan(&q.ID, &q.SessionID, &q.QuestionID, &respBytes, &q.IsCorrect, &q.RawScore, &q.TimeSpentSec, &q.CreatedAt); err != nil {
			return nil, err
		}
		q.UserResponse = respBytes
		responses = append(responses, q)
	}
	return responses, rows.Err()
}

func (r *SessionRepo) GetUserSessions(ctx context.Context, userID string) ([]models.TestSession, error) {
	query := `SELECT id, user_id, candidate_name, status, current_stage, stage_name, difficulty_level, COALESCE(theta, 0.0), COALESCE(theta_se, 1.0), COALESCE(mode, 'full'), overall_score, reading_score, listening_score, writing_score, speaking_score, literacy_score, comprehension_score, production_score, conversation_score, deadline_at, created_at, completed_at FROM test_sessions WHERE user_id = $1 ORDER BY created_at DESC`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []models.TestSession
	for rows.Next() {
		var s models.TestSession
		if err := rows.Scan(&s.ID, &s.UserID, &s.CandidateName, &s.Status, &s.CurrentStage, &s.StageName, &s.DifficultyLevel, &s.Theta, &s.ThetaSE, &s.Mode, &s.OverallScore, &s.ReadingScore, &s.ListeningScore, &s.WritingScore, &s.SpeakingScore, &s.LiteracyScore, &s.ComprehensionScore, &s.ProductionScore, &s.ConversationScore, &s.DeadlineAt, &s.CreatedAt, &s.CompletedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

func (r *SessionRepo) ListRecent(ctx context.Context, limit int) ([]models.TestSession, error) {
	if limit <= 0 {
		limit = 50
	} else if limit > 500 {
		limit = 500
	}
	query := `SELECT id, user_id, candidate_name, status, current_stage, stage_name, difficulty_level, COALESCE(theta, 0.0), COALESCE(theta_se, 1.0), COALESCE(mode, 'full'), overall_score, reading_score, listening_score, writing_score, speaking_score, literacy_score, comprehension_score, production_score, conversation_score, deadline_at, created_at, completed_at FROM test_sessions ORDER BY created_at DESC LIMIT $1`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []models.TestSession
	for rows.Next() {
		var s models.TestSession
		if err := rows.Scan(&s.ID, &s.UserID, &s.CandidateName, &s.Status, &s.CurrentStage, &s.StageName, &s.DifficultyLevel, &s.Theta, &s.ThetaSE, &s.Mode, &s.OverallScore, &s.ReadingScore, &s.ListeningScore, &s.WritingScore, &s.SpeakingScore, &s.LiteracyScore, &s.ComprehensionScore, &s.ProductionScore, &s.ConversationScore, &s.DeadlineAt, &s.CreatedAt, &s.CompletedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

func (r *SessionRepo) CountUserSessionsSince(ctx context.Context, userID string, since time.Time) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*) FROM test_sessions ts
		WHERE ts.user_id = $1 AND ts.created_at >= $2
		  AND COALESCE(ts.mode, 'full') = 'full'
	`, userID, since).Scan(&count)
	return count, err
}

func (r *SessionRepo) GetStats(ctx context.Context) (int, int, float64, map[string]int, error) {
	var total, completed, b1, b2, b3, b4 int
	var avgScore sql.NullFloat64

	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE status = 'COMPLETED')::int,
			AVG(overall_score) FILTER (WHERE status = 'COMPLETED' AND overall_score > 0),
			COUNT(*) FILTER (WHERE status = 'COMPLETED' AND overall_score > 0 AND overall_score < 65)::int,
			COUNT(*) FILTER (WHERE status = 'COMPLETED' AND overall_score >= 65 AND overall_score < 100)::int,
			COUNT(*) FILTER (WHERE status = 'COMPLETED' AND overall_score >= 100 AND overall_score < 130)::int,
			COUNT(*) FILTER (WHERE status = 'COMPLETED' AND overall_score >= 130)::int
		FROM test_sessions
	`).Scan(&total, &completed, &avgScore, &b1, &b2, &b3, &b4)
	if err != nil {
		return 0, 0, 0, nil, err
	}

	scoreDist := map[string]int{
		"10-60 (A2)":    b1,
		"65-95 (B1)":    b2,
		"100-125 (B2)":  b3,
		"130-160 (C1+)": b4,
	}

	avg := 0.0
	if avgScore.Valid {
		avg = avgScore.Float64
	}

	return total, completed, avg, scoreDist, nil
}

func (r *SessionRepo) DeleteEvaluation(ctx context.Context, evaluationID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `DELETE FROM evaluations WHERE id = $1`, evaluationID)
	return err
}

func (r *SessionRepo) SetEvaluationResponseID(ctx context.Context, evaluationID, responseID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx,
		`UPDATE evaluations SET response_id = $2 WHERE id = $1 AND response_id IS NULL`,
		evaluationID, responseID)
	return err
}

func (r *SessionRepo) SaveEvaluation(ctx context.Context, eval *models.EvaluationResult) error {
	if eval.CreatedAt.IsZero() {
		eval.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO evaluations (
			id, response_id, session_id, question_id, question_type, status, score,
			word_count, unique_words, lexical_diversity, academic_words, connectors,
			relevance_score, cefr_level, speaking_duration, wpm, recommendations,
			audio_url, transcript, transcript_source, provider, evaluator_version,
			feedback_status, feedback, evidence_spans, retry_count, last_error,
			speech_rate, pause_ratio, pause_count, filler_count, pronunciation_stability, pauses,
			pronunciation, rubric, next_action, created_at
		) VALUES (
			$1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12,
			$13, $14, $15, $16, $17,
			$18, $19, $20, $21, $22,
			$23, $24, $25, $26, $27,
			$28, $29, $30, $31, $32, $33,
			$34, $35, $36, $37
		)
		ON CONFLICT (session_id, question_id) DO UPDATE SET
			response_id = COALESCE(evaluations.response_id, EXCLUDED.response_id),
			question_type = EXCLUDED.question_type,
			status = EXCLUDED.status,
			score = EXCLUDED.score,
			word_count = EXCLUDED.word_count,
			unique_words = EXCLUDED.unique_words,
			lexical_diversity = EXCLUDED.lexical_diversity,
			academic_words = EXCLUDED.academic_words,
			connectors = EXCLUDED.connectors,
			relevance_score = EXCLUDED.relevance_score,
			cefr_level = EXCLUDED.cefr_level,
			speaking_duration = EXCLUDED.speaking_duration,
			wpm = EXCLUDED.wpm,
			recommendations = EXCLUDED.recommendations,
			audio_url = EXCLUDED.audio_url,
			transcript = EXCLUDED.transcript,
			transcript_source = EXCLUDED.transcript_source,
			provider = EXCLUDED.provider,
			evaluator_version = EXCLUDED.evaluator_version,
			feedback_status = EXCLUDED.feedback_status,
			feedback = EXCLUDED.feedback,
			evidence_spans = EXCLUDED.evidence_spans,
			retry_count = EXCLUDED.retry_count,
			last_error = EXCLUDED.last_error,
			speech_rate = EXCLUDED.speech_rate,
			pause_ratio = EXCLUDED.pause_ratio,
			pause_count = EXCLUDED.pause_count,
			filler_count = EXCLUDED.filler_count,
			pronunciation_stability = EXCLUDED.pronunciation_stability,
			pauses = EXCLUDED.pauses,
			pronunciation = EXCLUDED.pronunciation,
			rubric = EXCLUDED.rubric,
			next_action = EXCLUDED.next_action
		RETURNING id
	`
	academicJSON, err := marshalJSONSlice(eval.AcademicWords, len(eval.AcademicWords))
	if err != nil {
		return err
	}
	connectorsJSON, err := marshalJSONSlice(eval.Connectors, len(eval.Connectors))
	if err != nil {
		return err
	}
	recsJSON, err := marshalJSONSlice(eval.Recommendations, len(eval.Recommendations))
	if err != nil {
		return err
	}
	evidenceJSON, err := marshalJSONSlice(eval.EvidenceSpans, len(eval.EvidenceSpans))
	if err != nil {
		return err
	}
	pausesJSON, err := marshalJSONSlice(eval.Pauses, len(eval.Pauses))
	if err != nil {
		return err
	}
	rubricJSON, err := marshalJSONSlice(eval.Rubric, len(eval.Rubric))
	if err != nil {
		return err
	}
	pronunciationJSON, err := json.Marshal(eval.Pronunciation)
	if err != nil {
		return err
	}

	return execer(ctx, r.db).QueryRowContext(ctx, query,
		eval.ID, eval.ResponseID, eval.SessionID, eval.QuestionID, eval.QuestionType, eval.Status, eval.Score,
		eval.WordCount, eval.UniqueWords, eval.LexicalDiversity, academicJSON, connectorsJSON,
		eval.RelevanceScore, eval.CEFRLevel, eval.SpeakingDuration, eval.WPM, recsJSON,
		eval.AudioURL, eval.Transcript, eval.TranscriptSource, eval.Provider, eval.EvaluatorVersion,
		eval.FeedbackStatus, eval.Feedback, evidenceJSON, eval.RetryCount, eval.LastError,
		eval.SpeechRate, eval.PauseRatio, eval.PauseCount, eval.FillerCount, eval.PronunciationStability, pausesJSON,
		pronunciationJSON, rubricJSON, eval.NextAction, eval.CreatedAt,
	).Scan(&eval.ID)
}

func (r *SessionRepo) GetSessionEvaluations(ctx context.Context, sessionID string) ([]models.EvaluationResult, error) {
	query := `
		SELECT id, COALESCE(response_id::text, ''), session_id, question_id, question_type, status, score,
		       word_count, unique_words, lexical_diversity,
		       COALESCE(academic_words, '[]'::jsonb), COALESCE(connectors, '[]'::jsonb),
		       relevance_score, COALESCE(cefr_level, ''), speaking_duration, wpm,
		       COALESCE(recommendations, '[]'::jsonb),
		       COALESCE(audio_url, ''), COALESCE(transcript, ''), COALESCE(transcript_source, 'none'),
		       COALESCE(provider, ''), COALESCE(evaluator_version, ''),
		       COALESCE(feedback_status, 'completed'), COALESCE(feedback, ''),
		       COALESCE(evidence_spans, '[]'::jsonb), retry_count, COALESCE(last_error, ''),
		       speech_rate, pause_ratio, pause_count, filler_count, pronunciation_stability,
		       COALESCE(pauses, '[]'::jsonb),
		       COALESCE(pronunciation, 'null'::jsonb), COALESCE(rubric, '[]'::jsonb), COALESCE(next_action, ''), created_at
		FROM evaluations WHERE session_id = $1 ORDER BY created_at ASC
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var evals []models.EvaluationResult
	for rows.Next() {
		var e models.EvaluationResult
		var academicJSON, connectorsJSON, recsJSON, evidenceJSON, pausesJSON, pronunciationJSON, rubricJSON []byte
		if err := rows.Scan(
			&e.ID, &e.ResponseID, &e.SessionID, &e.QuestionID, &e.QuestionType, &e.Status, &e.Score,
			&e.WordCount, &e.UniqueWords, &e.LexicalDiversity, &academicJSON, &connectorsJSON,
			&e.RelevanceScore, &e.CEFRLevel, &e.SpeakingDuration, &e.WPM, &recsJSON,
			&e.AudioURL, &e.Transcript, &e.TranscriptSource, &e.Provider, &e.EvaluatorVersion,
			&e.FeedbackStatus, &e.Feedback, &evidenceJSON, &e.RetryCount, &e.LastError,
			&e.SpeechRate, &e.PauseRatio, &e.PauseCount, &e.FillerCount, &e.PronunciationStability, &pausesJSON,
			&pronunciationJSON, &rubricJSON, &e.NextAction, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(academicJSON, &e.AcademicWords)
		_ = json.Unmarshal(connectorsJSON, &e.Connectors)
		_ = json.Unmarshal(recsJSON, &e.Recommendations)
		_ = json.Unmarshal(evidenceJSON, &e.EvidenceSpans)
		_ = json.Unmarshal(pausesJSON, &e.Pauses)
		_ = json.Unmarshal(pronunciationJSON, &e.Pronunciation)
		_ = json.Unmarshal(rubricJSON, &e.Rubric)
		evals = append(evals, e)
	}
	return evals, rows.Err()
}

func (r *SessionRepo) UpdateEvaluation(ctx context.Context, eval *models.EvaluationResult) error {
	return r.SaveEvaluation(ctx, eval)
}

func (r *SessionRepo) CreateEvaluationJob(ctx context.Context, job *models.EvaluationJob) error {
	now := time.Now().UTC()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = job.CreatedAt
	}
	query := `
		INSERT INTO evaluation_jobs
			(id, session_id, question_id, evaluation_id, audio_path, audio_mime, client_transcript, mode,
			 status, attempts, max_attempts, next_attempt_at, last_error, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		job.ID, job.SessionID, job.QuestionID, job.EvaluationID, job.AudioPath, job.AudioMIME,
		job.ClientTranscript, job.Mode, job.Status, job.Attempts, job.MaxAttempts, job.NextAttemptAt,
		job.LastError, job.CreatedAt, job.UpdatedAt,
	)
	return err
}

func (r *SessionRepo) ClaimEvaluationJob(ctx context.Context) (*models.EvaluationJob, error) {
	query := `
		WITH claimed AS (
			SELECT id FROM evaluation_jobs
			WHERE (
				(status IN ('queued', 'retryable_failed') AND next_attempt_at <= NOW())
				OR (status = 'processing' AND attempts < max_attempts AND updated_at < NOW() - INTERVAL '2 minutes')
			)
			ORDER BY created_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE evaluation_jobs j
		SET status = 'processing', attempts = attempts + 1, updated_at = NOW()
		FROM claimed
		WHERE j.id = claimed.id
		RETURNING j.id, j.session_id, j.question_id, j.evaluation_id,
		          COALESCE(j.audio_path, ''), COALESCE(j.audio_mime, ''),
		          COALESCE(j.client_transcript, ''), j.mode, j.status, j.attempts, j.max_attempts,
		          COALESCE(j.next_attempt_at, NOW()), COALESCE(j.last_error, ''), j.created_at, j.updated_at
	`
	var job models.EvaluationJob
	err := execer(ctx, r.db).QueryRowContext(ctx, query).Scan(
		&job.ID, &job.SessionID, &job.QuestionID, &job.EvaluationID, &job.AudioPath,
		&job.AudioMIME, &job.ClientTranscript, &job.Mode, &job.Status, &job.Attempts, &job.MaxAttempts,
		&job.NextAttemptAt, &job.LastError, &job.CreatedAt, &job.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (r *SessionRepo) CompleteEvaluationJob(ctx context.Context, jobID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE evaluation_jobs SET status = 'completed', updated_at = NOW() WHERE id = $1`, jobID)
	return err
}

func (r *SessionRepo) FailEvaluationJob(ctx context.Context, jobID string, retryAt time.Time, lastError string) error {
	query := `
		WITH failed AS (
			UPDATE evaluation_jobs
			SET status = CASE WHEN attempts >= max_attempts THEN 'permanently_failed' ELSE 'retryable_failed' END,
			    next_attempt_at = $2,
			    last_error = $3,
			    updated_at = NOW()
			WHERE id = $1
			RETURNING evaluation_id, status, last_error
		), failed_evaluations AS (
			UPDATE evaluations e
			SET status = 'FAILED',
			    feedback_status = 'permanently_failed',
			    last_error = f.last_error
			FROM failed f
			WHERE e.id = f.evaluation_id
			  AND f.status = 'permanently_failed'
		)
		SELECT 1
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, jobID, retryAt, lastError)
	return err
}

func (r *SessionRepo) ReapStaleEvaluationJobs(ctx context.Context) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		WITH reaped AS (
			UPDATE evaluation_jobs
			SET status = 'permanently_failed',
			    last_error = CASE WHEN COALESCE(last_error, '') = '' THEN 'processing lease expired after max attempts' ELSE last_error END,
			    updated_at = NOW()
			WHERE status = 'processing'
			  AND attempts >= max_attempts
			  AND updated_at < NOW() - INTERVAL '2 minutes'
			RETURNING evaluation_id, last_error
		), failed_evaluations AS (
			UPDATE evaluations e
			SET status = 'FAILED',
			    feedback_status = 'permanently_failed',
			    last_error = COALESCE(NULLIF(e.last_error, ''), r.last_error)
			FROM reaped r
			WHERE e.id = r.evaluation_id
		)
		SELECT count(*) FROM reaped
	`).Scan(&count)
	return count, err
}

func (r *SessionRepo) EvaluationQueueStats(ctx context.Context) (*models.EvaluationQueueStats, error) {
	var stats models.EvaluationQueueStats
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status = 'queued'),
			COUNT(*) FILTER (WHERE status = 'processing'),
			COUNT(*) FILTER (WHERE status = 'retryable_failed'),
			COUNT(*) FILTER (WHERE status = 'permanently_failed'),
			COALESCE(EXTRACT(EPOCH FROM (NOW() - MIN(created_at) FILTER (WHERE status = 'processing'))), 0)::bigint
		FROM evaluation_jobs
		WHERE status IN ('queued', 'processing', 'retryable_failed', 'permanently_failed')
	`).Scan(&stats.Queued, &stats.Processing, &stats.RetryableFailed, &stats.PermanentlyFailed, &stats.OldestProcessingAgeSec)
	if err != nil {
		return nil, err
	}
	return &stats, nil
}

func (r *SessionRepo) CountPendingEvaluationJobs(ctx context.Context, sessionID string) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT COUNT(*) FROM evaluation_jobs
		WHERE session_id = $1 AND status IN ('queued', 'processing', 'retryable_failed')
	`, sessionID).Scan(&count)
	return count, err
}

func (r *SessionRepo) DeleteMediaAsset(ctx context.Context, assetID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `DELETE FROM media_assets WHERE id = $1`, assetID)
	return err
}

func (r *SessionRepo) SaveMediaAsset(ctx context.Context, asset *models.MediaAsset) error {
	if asset.CreatedAt.IsZero() {
		asset.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO media_assets (
			id, user_id, session_id, question_id, file_type, file_path, url, file_size, duration_sec, created_at
		) VALUES (
			$1, $2, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $10
		)
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		asset.ID, asset.UserID, asset.SessionID, asset.QuestionID, asset.FileType, asset.FilePath, asset.URL, asset.FileSize, asset.DurationSec, asset.CreatedAt,
	)
	return err
}

func (r *SessionRepo) DeleteMediaAssetsBySession(ctx context.Context, sessionID string) ([]string, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `DELETE FROM media_assets WHERE session_id = $1 RETURNING file_path`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	paths := []string{}
	for rows.Next() {
		var path sql.NullString
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		if path.Valid && path.String != "" {
			paths = append(paths, path.String)
		}
	}
	return paths, rows.Err()
}

func (r *SessionRepo) GetMediaAssetByID(ctx context.Context, id string) (*models.MediaAsset, error) {
	query := `
		SELECT id, user_id, COALESCE(session_id::text, ''), COALESCE(question_id, ''), file_type, file_path, url, file_size, duration_sec, created_at
		FROM media_assets WHERE id = $1
	`
	var a models.MediaAsset
	err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&a.ID, &a.UserID, &a.SessionID, &a.QuestionID, &a.FileType, &a.FilePath, &a.URL, &a.FileSize, &a.DurationSec, &a.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// --- Certificates ---

type CertRepo struct{ db *sql.DB }

func (r *CertRepo) Create(ctx context.Context, c *models.Certificate) error {
	if c.IssuedAt.IsZero() {
		c.IssuedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO certificates (id, user_id, test_session_id, candidate_name, overall_score, reading_score, listening_score, writing_score, speaking_score, literacy_score, comprehension_score, production_score, conversation_score, issued_at, pdf_url)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (test_session_id) DO NOTHING
	`
	res, err := execer(ctx, r.db).ExecContext(ctx, query, c.ID, c.UserID, c.TestSessionID, c.CandidateName, c.OverallScore, c.ReadingScore, c.ListeningScore, c.WritingScore, c.SpeakingScore, c.LiteracyScore, c.ComprehensionScore, c.ProductionScore, c.ConversationScore, c.IssuedAt, c.PDFURL)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err == nil && affected == 0 {
		return repository.ErrCertificateExists
	}
	return nil
}

func (r *CertRepo) GetByID(ctx context.Context, id string) (*models.Certificate, error) {
	query := `SELECT id, user_id, test_session_id, candidate_name, overall_score, COALESCE(reading_score, 0), COALESCE(listening_score, 0), COALESCE(writing_score, 0), COALESCE(speaking_score, 0), literacy_score, comprehension_score, production_score, conversation_score, issued_at, COALESCE(pdf_url, '') FROM certificates WHERE id = $1`
	var c models.Certificate
	err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&c.ID, &c.UserID, &c.TestSessionID, &c.CandidateName, &c.OverallScore, &c.ReadingScore, &c.ListeningScore, &c.WritingScore, &c.SpeakingScore, &c.LiteracyScore, &c.ComprehensionScore, &c.ProductionScore, &c.ConversationScore, &c.IssuedAt, &c.PDFURL,
	)
	if err != nil {
		return nil, err
	}
	c.IsVerified = true
	return &c, nil
}

func (r *CertRepo) GetByUserID(ctx context.Context, userID string) ([]models.Certificate, error) {
	query := `SELECT id, user_id, test_session_id, candidate_name, overall_score, COALESCE(reading_score, 0), COALESCE(listening_score, 0), COALESCE(writing_score, 0), COALESCE(speaking_score, 0), literacy_score, comprehension_score, production_score, conversation_score, issued_at, COALESCE(pdf_url, '') FROM certificates WHERE user_id = $1 ORDER BY issued_at DESC`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var certs []models.Certificate
	for rows.Next() {
		var c models.Certificate
		if err := rows.Scan(&c.ID, &c.UserID, &c.TestSessionID, &c.CandidateName, &c.OverallScore, &c.ReadingScore, &c.ListeningScore, &c.WritingScore, &c.SpeakingScore, &c.LiteracyScore, &c.ComprehensionScore, &c.ProductionScore, &c.ConversationScore, &c.IssuedAt, &c.PDFURL); err != nil {
			return nil, err
		}
		c.IsVerified = true
		certs = append(certs, c)
	}
	return certs, rows.Err()
}

func (r *CertRepo) GetBySessionID(ctx context.Context, sessionID string) (*models.Certificate, error) {
	query := `SELECT id, user_id, test_session_id, candidate_name, overall_score, COALESCE(reading_score, 0), COALESCE(listening_score, 0), COALESCE(writing_score, 0), COALESCE(speaking_score, 0), literacy_score, comprehension_score, production_score, conversation_score, issued_at, COALESCE(pdf_url, '') FROM certificates WHERE test_session_id = $1`
	var c models.Certificate
	err := execer(ctx, r.db).QueryRowContext(ctx, query, sessionID).Scan(
		&c.ID, &c.UserID, &c.TestSessionID, &c.CandidateName, &c.OverallScore, &c.ReadingScore, &c.ListeningScore, &c.WritingScore, &c.SpeakingScore, &c.LiteracyScore, &c.ComprehensionScore, &c.ProductionScore, &c.ConversationScore, &c.IssuedAt, &c.PDFURL,
	)
	if err != nil {
		return nil, err
	}
	c.IsVerified = true
	return &c, nil
}

func (r *CertRepo) Count(ctx context.Context) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT COUNT(*) FROM certificates`).Scan(&count)
	return count, err
}

// --- Banners ---

type BannerRepo struct{ db *sql.DB }

func (r *BannerRepo) GetActiveByPlacement(ctx context.Context, placement string) ([]models.AdBanner, error) {
	query := `SELECT id, placement, COALESCE(image_url, ''), target_url, alt_text, COALESCE(is_active, true), COALESCE(impressions, 0), COALESCE(clicks, 0), created_at FROM ad_banners WHERE is_active = true`
	var args []interface{}
	if placement != "" {
		query += " AND placement = $1"
		args = append(args, placement)
	}

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var banners []models.AdBanner
	for rows.Next() {
		var b models.AdBanner
		if err := rows.Scan(&b.ID, &b.Placement, &b.ImageURL, &b.TargetURL, &b.AltText, &b.IsActive, &b.Impressions, &b.Clicks, &b.CreatedAt); err != nil {
			return nil, err
		}
		banners = append(banners, b)
	}
	return banners, rows.Err()
}

func (r *BannerRepo) ListAll(ctx context.Context) ([]models.AdBanner, error) {
	query := `SELECT id, placement, COALESCE(image_url, ''), target_url, alt_text, COALESCE(is_active, true), COALESCE(impressions, 0), COALESCE(clicks, 0), created_at FROM ad_banners ORDER BY created_at DESC`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var banners []models.AdBanner
	for rows.Next() {
		var b models.AdBanner
		if err := rows.Scan(&b.ID, &b.Placement, &b.ImageURL, &b.TargetURL, &b.AltText, &b.IsActive, &b.Impressions, &b.Clicks, &b.CreatedAt); err != nil {
			return nil, err
		}
		banners = append(banners, b)
	}
	return banners, rows.Err()
}

func (r *BannerRepo) Create(ctx context.Context, b *models.AdBanner) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	query := `INSERT INTO ad_banners (id, placement, image_url, target_url, alt_text, is_active, impressions, clicks, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, b.ID, b.Placement, b.ImageURL, b.TargetURL, b.AltText, b.IsActive, b.Impressions, b.Clicks, b.CreatedAt)
	return err
}

func (r *BannerRepo) Update(ctx context.Context, b *models.AdBanner) error {
	query := `UPDATE ad_banners SET placement = $1, image_url = $2, target_url = $3, alt_text = $4, is_active = $5 WHERE id = $6`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, b.Placement, b.ImageURL, b.TargetURL, b.AltText, b.IsActive, b.ID)
	return err
}

func (r *BannerRepo) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM ad_banners WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *BannerRepo) RecordClick(ctx context.Context, id string) error {
	query := `UPDATE ad_banners SET clicks = clicks + 1 WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *BannerRepo) RecordImpression(ctx context.Context, id string) error {
	query := `UPDATE ad_banners SET impressions = impressions + 1 WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *BannerRepo) GetStats(ctx context.Context) (int, int, error) {
	var active, clicks int
	if err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE is_active = true)::int,
			COALESCE(SUM(clicks), 0)::int
		FROM ad_banners
	`).Scan(&active, &clicks); err != nil {
		return 0, 0, err
	}
	return active, clicks, nil
}

// --- Institutions ---

type InstitutionRepo struct{ db *sql.DB }

func (r *InstitutionRepo) List(ctx context.Context, search, country string, minScore int, category string) ([]models.Institution, error) {
	query := `SELECT id, name, country, city, COALESCE(state, ''), min_score, COALESCE(subscore_reqs, ''), latitude, longitude, website_url, COALESCE(logo_url, ''), COALESCE(category, ''), COALESCE(acceptance_rate, ''), COALESCE(programs, '{}'), created_at FROM institutions WHERE 1=1`
	var args []interface{}
	idx := 1

	if minScore > 0 {
		query += fmt.Sprintf(" AND min_score <= $%d", idx)
		args = append(args, minScore)
		idx++
	}
	if country != "" {
		query += fmt.Sprintf(` AND LOWER(country) LIKE $%d ESCAPE '\'`, idx)
		args = append(args, "%"+escapeLike(strings.ToLower(country))+"%")
		idx++
	}
	if category != "" {
		query += fmt.Sprintf(` AND LOWER(COALESCE(category, '')) LIKE $%d ESCAPE '\'`, idx)
		args = append(args, "%"+escapeLike(strings.ToLower(category))+"%")
		idx++
	}
	if search != "" {
		query += fmt.Sprintf(` AND (LOWER(name) LIKE $%d ESCAPE '\' OR LOWER(city) LIKE $%d ESCAPE '\' OR LOWER(country) LIKE $%d ESCAPE '\')`, idx, idx, idx)
		args = append(args, "%"+escapeLike(strings.ToLower(search))+"%")
		idx++
	}

	query += " ORDER BY min_score DESC, name ASC"

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []models.Institution
	for rows.Next() {
		var inst models.Institution
		var programs pq.StringArray
		if err := rows.Scan(
			&inst.ID, &inst.Name, &inst.Country, &inst.City, &inst.State,
			&inst.MinScore, &inst.SubscoreReqs, &inst.Latitude, &inst.Longitude,
			&inst.WebsiteURL, &inst.LogoURL, &inst.Category, &inst.AcceptanceRate,
			&programs, &inst.CreatedAt,
		); err != nil {
			return nil, err
		}
		inst.Programs = []string(programs)
		list = append(list, inst)
	}

	return list, rows.Err()
}

func (r *InstitutionRepo) GetByID(ctx context.Context, id string) (*models.Institution, error) {
	query := `SELECT id, name, country, city, COALESCE(state, ''), min_score, COALESCE(subscore_reqs, ''), latitude, longitude, website_url, COALESCE(logo_url, ''), COALESCE(category, ''), COALESCE(acceptance_rate, ''), COALESCE(programs, '{}'), created_at FROM institutions WHERE id = $1`
	var inst models.Institution
	var programs pq.StringArray
	err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&inst.ID, &inst.Name, &inst.Country, &inst.City, &inst.State,
		&inst.MinScore, &inst.SubscoreReqs, &inst.Latitude, &inst.Longitude,
		&inst.WebsiteURL, &inst.LogoURL, &inst.Category, &inst.AcceptanceRate,
		&programs, &inst.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	inst.Programs = []string(programs)
	return &inst, nil
}

func (r *InstitutionRepo) Create(ctx context.Context, inst *models.Institution) error {
	if inst.CreatedAt.IsZero() {
		inst.CreatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO institutions (id, name, country, city, state, min_score, subscore_reqs, latitude, longitude, website_url, logo_url, category, acceptance_rate, programs, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		inst.ID, inst.Name, inst.Country, inst.City, inst.State,
		inst.MinScore, inst.SubscoreReqs, inst.Latitude, inst.Longitude,
		inst.WebsiteURL, inst.LogoURL, inst.Category, inst.AcceptanceRate,
		pq.Array(inst.Programs), inst.CreatedAt,
	)
	return err
}

func (r *InstitutionRepo) Update(ctx context.Context, inst *models.Institution) error {
	query := `
		UPDATE institutions
		SET name = $1, country = $2, city = $3, state = $4, min_score = $5,
		    subscore_reqs = $6, latitude = $7, longitude = $8, website_url = $9,
		    logo_url = $10, category = $11, acceptance_rate = $12, programs = $13
		WHERE id = $14
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		inst.Name, inst.Country, inst.City, inst.State, inst.MinScore,
		inst.SubscoreReqs, inst.Latitude, inst.Longitude, inst.WebsiteURL,
		inst.LogoURL, inst.Category, inst.AcceptanceRate, pq.Array(inst.Programs), inst.ID,
	)
	return err
}

func (r *InstitutionRepo) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM institutions WHERE id = $1`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, id)
	return err
}

func (r *InstitutionRepo) Count(ctx context.Context) (int, error) {
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT COUNT(*) FROM institutions`).Scan(&count)
	return count, err
}

// --- Study, Goals, Error Notebook and SRS ---

type StudyRepo struct{ db *sql.DB }

func (r *StudyRepo) GetGoals(ctx context.Context, userID string) (*models.UserGoal, error) {
	query := `
		SELECT user_id, target_score, target_date, daily_minutes, COALESCE(target_university_id, ''),
		       COALESCE(timezone, 'UTC'), COALESCE(weekday_minutes, '{}'::jsonb), updated_at
		FROM user_goals
		WHERE user_id = $1
	`
	var g models.UserGoal
	var scheduleBytes []byte
	err := execer(ctx, r.db).QueryRowContext(ctx, query, userID).Scan(
		&g.UserID, &g.TargetScore, &g.TargetDate, &g.DailyMinutes, &g.TargetUniversityID,
		&g.Timezone, &scheduleBytes, &g.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		// "No goal yet" is a normal state: the student has not chosen a target.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(scheduleBytes) > 0 {
		_ = json.Unmarshal(scheduleBytes, &g.WeekdayMinutes)
	}
	return &g, nil
}

func (r *StudyRepo) UpsertGoals(ctx context.Context, goal *models.UserGoal) error {
	tz := goal.Timezone
	if tz == "" {
		tz = "UTC"
	}
	scheduleBytes := []byte(`{}`)
	if len(goal.WeekdayMinutes) > 0 {
		if b, err := json.Marshal(goal.WeekdayMinutes); err == nil {
			scheduleBytes = b
		}
	}
	query := `
		INSERT INTO user_goals (user_id, target_score, target_date, daily_minutes, target_university_id, timezone, weekday_minutes, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			target_score = EXCLUDED.target_score,
			target_date = EXCLUDED.target_date,
			daily_minutes = EXCLUDED.daily_minutes,
			target_university_id = EXCLUDED.target_university_id,
			timezone = EXCLUDED.timezone,
			weekday_minutes = EXCLUDED.weekday_minutes,
			updated_at = NOW()
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		goal.UserID, goal.TargetScore, goal.TargetDate, goal.DailyMinutes, goal.TargetUniversityID, tz, scheduleBytes,
	)
	return err
}

func (r *StudyRepo) ListShortlist(ctx context.Context, userID string) ([]models.ShortlistItem, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT user_id, institution_id, institution_name, country, min_score,
		       COALESCE(requirement_source, ''), COALESCE(requirement_checked_at, ''),
		       COALESCE(notes, ''), created_at
		FROM user_shortlist
		WHERE user_id = $1
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]models.ShortlistItem, 0)
	for rows.Next() {
		var it models.ShortlistItem
		if err := rows.Scan(
			&it.UserID, &it.InstitutionID, &it.InstitutionName, &it.Country,
			&it.MinScore, &it.RequirementSource, &it.RequirementCheckedAt,
			&it.Notes, &it.CreatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func (r *StudyRepo) SaveShortlistItem(ctx context.Context, item *models.ShortlistItem) error {
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO user_shortlist (
			user_id, institution_id, institution_name, country, min_score,
			requirement_source, requirement_checked_at, notes, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (user_id, institution_id) DO UPDATE SET
			institution_name = EXCLUDED.institution_name,
			country = EXCLUDED.country,
			min_score = EXCLUDED.min_score,
			requirement_source = EXCLUDED.requirement_source,
			requirement_checked_at = EXCLUDED.requirement_checked_at,
			notes = EXCLUDED.notes
	`, item.UserID, item.InstitutionID, item.InstitutionName, item.Country, item.MinScore,
		item.RequirementSource, item.RequirementCheckedAt, item.Notes, item.CreatedAt,
	)
	return err
}

func (r *StudyRepo) RemoveShortlistItem(ctx context.Context, userID, institutionID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		DELETE FROM user_shortlist WHERE user_id = $1 AND institution_id = $2
	`, userID, institutionID)
	return err
}

func (r *StudyRepo) GetErrors(ctx context.Context, userID string) ([]models.UserErrorItem, error) {
	query := `
		SELECT id, user_id,
		       COALESCE(question_id, ''),
		       question_type,
		       COALESCE(skill, ''),
		       prompt, user_answer, correct_answer,
		       COALESCE(explanation, ''),
		       COALESCE(error_category, 'general'),
		       COALESCE(error_rule, ''),
		       COALESCE(context_variants, '[]'::jsonb),
		       consecutive_successes, attempts_count,
		       mastered,
		       COALESCE(interval_days, 1),
		       COALESCE(easiness_factor, 2.5),
		       next_review_at,
		       last_reviewed_at, created_at
		FROM user_errors
		WHERE user_id = $1
		ORDER BY created_at DESC
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var errors []models.UserErrorItem
	for rows.Next() {
		var item models.UserErrorItem
		var variantsBytes []byte
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.QuestionID, &item.QuestionType, &item.Skill,
			&item.Prompt, &item.UserAnswer, &item.CorrectAnswer,
			&item.Explanation, &item.ErrorCategory, &item.ErrorRule, &variantsBytes,
			&item.ConsecutiveSuccesses, &item.AttemptsCount,
			&item.Mastered, &item.IntervalDays, &item.EasinessFactor, &item.NextReviewAt,
			&item.LastReviewedAt, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(variantsBytes, &item.ContextVariants)
		errors = append(errors, item)
	}
	if errors == nil {
		errors = []models.UserErrorItem{}
	}
	return errors, rows.Err()
}

func (r *StudyRepo) GetErrorByID(ctx context.Context, userID, errorID string) (*models.UserErrorItem, error) {
	query := `
		SELECT id, user_id,
		       COALESCE(question_id, ''),
		       question_type,
		       COALESCE(skill, ''),
		       prompt, user_answer, correct_answer,
		       COALESCE(explanation, ''),
		       COALESCE(error_category, 'general'),
		       COALESCE(error_rule, ''),
		       COALESCE(context_variants, '[]'::jsonb),
		       consecutive_successes, attempts_count,
		       mastered,
		       COALESCE(interval_days, 1),
		       COALESCE(easiness_factor, 2.5),
		       next_review_at,
		       last_reviewed_at, created_at
		FROM user_errors
		WHERE user_id = $1 AND id = $2
	`
	var item models.UserErrorItem
	var variantsBytes []byte
	err := execer(ctx, r.db).QueryRowContext(ctx, query, userID, errorID).Scan(
		&item.ID, &item.UserID, &item.QuestionID, &item.QuestionType, &item.Skill,
		&item.Prompt, &item.UserAnswer, &item.CorrectAnswer,
		&item.Explanation, &item.ErrorCategory, &item.ErrorRule, &variantsBytes,
		&item.ConsecutiveSuccesses, &item.AttemptsCount,
		&item.Mastered, &item.IntervalDays, &item.EasinessFactor, &item.NextReviewAt,
		&item.LastReviewedAt, &item.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(variantsBytes, &item.ContextVariants)
	return &item, nil
}

func (r *StudyRepo) SaveError(ctx context.Context, item *models.UserErrorItem) error {
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	variantsBytes, err := marshalJSONSlice(item.ContextVariants, len(item.ContextVariants))
	if err != nil {
		return err
	}
	category := item.ErrorCategory
	if category == "" {
		category = "general"
	}
	intervalDays := item.IntervalDays
	if intervalDays < 1 {
		intervalDays = 1
	}
	ef := item.EasinessFactor
	if ef < 1.3 {
		ef = 2.5
	}
	query := `
		INSERT INTO user_errors (
			id, user_id, question_id, question_type, skill, prompt, user_answer, correct_answer,
			explanation, error_category, error_rule, context_variants,
			consecutive_successes, attempts_count, mastered,
			interval_days, easiness_factor, next_review_at,
			last_reviewed_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
		ON CONFLICT (id) DO UPDATE SET
			question_id = COALESCE(NULLIF(EXCLUDED.question_id, ''), user_errors.question_id),
			skill = COALESCE(NULLIF(EXCLUDED.skill, ''), user_errors.skill),
			user_answer = EXCLUDED.user_answer,
			consecutive_successes = EXCLUDED.consecutive_successes,
			attempts_count = EXCLUDED.attempts_count,
			mastered = EXCLUDED.mastered,
			interval_days = EXCLUDED.interval_days,
			easiness_factor = EXCLUDED.easiness_factor,
			next_review_at = EXCLUDED.next_review_at,
			error_category = EXCLUDED.error_category,
			error_rule = EXCLUDED.error_rule,
			context_variants = EXCLUDED.context_variants,
			last_reviewed_at = EXCLUDED.last_reviewed_at
		WHERE user_errors.user_id = EXCLUDED.user_id
	`
	_, err = execer(ctx, r.db).ExecContext(ctx, query,
		item.ID, item.UserID, item.QuestionID, item.QuestionType, item.Skill,
		item.Prompt, item.UserAnswer, item.CorrectAnswer,
		item.Explanation, category, item.ErrorRule, variantsBytes,
		item.ConsecutiveSuccesses, item.AttemptsCount, item.Mastered,
		intervalDays, ef, item.NextReviewAt,
		item.LastReviewedAt, item.CreatedAt,
	)
	return err
}

func (r *StudyRepo) DeleteError(ctx context.Context, userID, errorID string) error {
	query := `DELETE FROM user_errors WHERE user_id = $1 AND id = $2`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, errorID)
	return err
}

func (r *StudyRepo) RecordActivity(ctx context.Context, userID, activityDate, source string) error {
	query := `
		INSERT INTO user_activity (user_id, activity_date, source)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, activity_date) DO UPDATE SET source = EXCLUDED.source
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, activityDate, source)
	return err
}

func (r *StudyRepo) RecordAIUsage(ctx context.Context, event *models.AIUsageEvent) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO ai_usage_events (id, kind, model, prompt_tokens, completion_tokens, created_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, event.ID, event.Kind, event.Model, event.PromptTokens, event.CompletionTokens)
	return err
}

func (r *StudyRepo) AIUsageSummary(ctx context.Context, since time.Time) ([]models.AIUsageRow, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, model, kind,
		       COUNT(*)::int, COALESCE(SUM(prompt_tokens), 0)::int, COALESCE(SUM(completion_tokens), 0)::int
		FROM ai_usage_events
		WHERE created_at >= $1
		GROUP BY day, model, kind
		ORDER BY day DESC, model ASC
	`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []models.AIUsageRow{}
	for rows.Next() {
		var row models.AIUsageRow
		if err := rows.Scan(&row.Day, &row.Model, &row.Kind, &row.Calls, &row.PromptTokens, &row.CompletionTokens); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (r *StudyRepo) AwardXP(ctx context.Context, event *models.XPEvent) (bool, error) {
	metadata := event.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	result, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO xp_events (id, user_id, event_type, idempotency_key, xp, metadata, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (user_id, idempotency_key) DO NOTHING
	`, event.ID, event.UserID, event.EventType, event.IdempotencyKey, event.XP, metadata)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *StudyRepo) XPTotal(ctx context.Context, userID string) (int, error) {
	var total int
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT COALESCE(SUM(xp), 0) FROM xp_events WHERE user_id = $1`, userID).Scan(&total)
	return total, err
}

func (r *StudyRepo) XPBetween(ctx context.Context, userID string, from, to time.Time) (int, error) {
	var total int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT COALESCE(SUM(xp), 0) FROM xp_events
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
	`, userID, from, to).Scan(&total)
	return total, err
}

func (r *StudyRepo) XPHistory(ctx context.Context, userID string, limit int) ([]models.XPEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, event_type, idempotency_key, xp, metadata, created_at
		FROM xp_events WHERE user_id = $1
		ORDER BY created_at DESC LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []models.XPEvent{}
	for rows.Next() {
		var event models.XPEvent
		if err := rows.Scan(&event.ID, &event.UserID, &event.EventType, &event.IdempotencyKey, &event.XP, &event.Metadata, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *StudyRepo) GetActivityDates(ctx context.Context, userID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 90
	}
	query := `
		SELECT activity_date::text
		FROM user_activity
		WHERE user_id = $1
		ORDER BY activity_date DESC
		LIMIT $2
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dates := []string{}
	for rows.Next() {
		var date string
		if err := rows.Scan(&date); err != nil {
			return nil, err
		}
		dates = append(dates, date)
	}
	return dates, rows.Err()
}

func (r *StudyRepo) CompletePlanTask(ctx context.Context, userID, taskID, taskDate, source string) error {
	query := `
		INSERT INTO study_plan_task_completions (user_id, task_id, task_date, source, completed_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (user_id, task_id, task_date) DO UPDATE SET
			source = EXCLUDED.source,
			completed_at = EXCLUDED.completed_at
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, taskID, taskDate, source)
	return err
}

func (r *StudyRepo) GetPlanTaskCompletions(ctx context.Context, userID, taskDate string) (map[string]time.Time, error) {
	query := `SELECT task_id, completed_at FROM study_plan_task_completions WHERE user_id = $1 AND task_date = $2`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID, taskDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]time.Time{}
	for rows.Next() {
		var taskID string
		var completedAt time.Time
		if err := rows.Scan(&taskID, &completedAt); err != nil {
			return nil, err
		}
		result[taskID] = completedAt
	}
	return result, rows.Err()
}

func (r *StudyRepo) GetSRSStats(ctx context.Context, userID string) (*models.SRSStats, error) {
	query := `
		SELECT streak_days, COALESCE(last_studied_date, ''), total_reviewed
		FROM user_srs_stats
		WHERE user_id = $1
	`
	var stats models.SRSStats
	err := execer(ctx, r.db).QueryRowContext(ctx, query, userID).Scan(
		&stats.StreakDays, &stats.LastStudiedDate, &stats.TotalReviewed,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return &models.SRSStats{StreakDays: 0, LastStudiedDate: "", TotalReviewed: 0}, nil
		}
		return nil, err
	}
	return &stats, nil
}

func (r *StudyRepo) SaveSRSStats(ctx context.Context, userID string, stats *models.SRSStats) error {
	query := `
		INSERT INTO user_srs_stats (user_id, streak_days, last_studied_date, total_reviewed, updated_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			streak_days = EXCLUDED.streak_days,
			last_studied_date = EXCLUDED.last_studied_date,
			total_reviewed = EXCLUDED.total_reviewed,
			updated_at = NOW()
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		userID, stats.StreakDays, stats.LastStudiedDate, stats.TotalReviewed,
	)
	return err
}

func (r *StudyRepo) GetSRSCards(ctx context.Context, userID string) (map[string]models.SRSCardProgress, error) {
	query := `
		SELECT card_id, interval_days, repetitions, easiness_factor, due_date, last_reviewed_at
		FROM user_srs_cards
		WHERE user_id = $1
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make(map[string]models.SRSCardProgress)
	for rows.Next() {
		var c models.SRSCardProgress
		if err := rows.Scan(
			&c.CardID, &c.IntervalDays, &c.Repetitions, &c.EasinessFactor, &c.DueDate, &c.LastReviewedAt,
		); err != nil {
			return nil, err
		}
		cards[c.CardID] = c
	}
	return cards, rows.Err()
}

func (r *StudyRepo) SaveSRSCard(ctx context.Context, userID string, card *models.SRSCardProgress) error {
	query := `
		INSERT INTO user_srs_cards (user_id, card_id, interval_days, repetitions, easiness_factor, due_date, last_reviewed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, card_id) DO UPDATE SET
			interval_days = EXCLUDED.interval_days,
			repetitions = EXCLUDED.repetitions,
			easiness_factor = EXCLUDED.easiness_factor,
			due_date = EXCLUDED.due_date,
			last_reviewed_at = EXCLUDED.last_reviewed_at
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		userID, card.CardID, card.IntervalDays, card.Repetitions, card.EasinessFactor, card.DueDate, card.LastReviewedAt,
	)
	return err
}

func (r *StudyRepo) RecordLearningEvent(ctx context.Context, event *models.LearningEvent) (bool, error) {
	payload := event.Payload
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	result, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO learning_events (id, user_id, event_type, payload, idempotency_key, created_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (user_id, idempotency_key) DO NOTHING
	`, event.ID, event.UserID, event.EventType, payload, event.IdempotencyKey)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *StudyRepo) ListLearningEvents(ctx context.Context, userID string, limit int) ([]models.LearningEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, event_type, payload, idempotency_key, created_at
		FROM learning_events
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []models.LearningEvent
	for rows.Next() {
		var event models.LearningEvent
		if err := rows.Scan(&event.ID, &event.UserID, &event.EventType, &event.Payload, &event.IdempotencyKey, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if events == nil {
		events = []models.LearningEvent{}
	}
	return events, rows.Err()
}

func (r *StudyRepo) CreatePracticeAssignment(ctx context.Context, assignment *models.PracticeAssignment) error {
	payload := assignment.ContentPayload
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	answers := assignment.CorrectAnswers
	if len(answers) == 0 {
		answers = []byte(`{}`)
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO practice_assignments (id, user_id, question_id, question_type, difficulty_band, content_payload, correct_answers, time_limit_sec, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
	`, assignment.AssignmentID, assignment.UserID, assignment.QuestionID, assignment.QuestionType, assignment.DifficultyBand, payload, answers, assignment.TimeLimitSec)
	return err
}

func (r *StudyRepo) GetPracticeAssignment(ctx context.Context, userID, assignmentID string) (*models.PracticeAssignment, error) {
	row := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, user_id, question_id, question_type, difficulty_band, content_payload, correct_answers, time_limit_sec, created_at, consumed_at, COALESCE(attempt_id::text, '')
		FROM practice_assignments
		WHERE id = $1 AND user_id = $2 AND consumed_at IS NULL AND created_at >= NOW() - INTERVAL '24 hours'
	`, assignmentID, userID)

	var a models.PracticeAssignment
	err := row.Scan(&a.AssignmentID, &a.UserID, &a.QuestionID, &a.QuestionType, &a.DifficultyBand, &a.ContentPayload, &a.CorrectAnswers, &a.TimeLimitSec, &a.CreatedAt, &a.ConsumedAt, &a.AttemptID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, repository.ErrPracticeAssignmentUnavailable
		}
		return nil, err
	}
	return &a, nil
}

func (r *StudyRepo) SubmitPracticeAssignment(ctx context.Context, userID, assignmentID string, attempt *models.PracticeAttempt) error {
	return runInTx(ctx, r.db, func(txCtx context.Context) error {
		db := execer(txCtx, r.db)
		var consumedAt *time.Time
		err := db.QueryRowContext(txCtx, `
			SELECT consumed_at FROM practice_assignments
			WHERE id = $1 AND user_id = $2 AND created_at >= NOW() - INTERVAL '24 hours'
			FOR UPDATE
		`, assignmentID, userID).Scan(&consumedAt)
		if errors.Is(err, sql.ErrNoRows) || consumedAt != nil {
			return repository.ErrPracticeAssignmentUnavailable
		}
		if err != nil {
			return err
		}

		userResp := attempt.UserResponse
		if len(userResp) == 0 {
			userResp = []byte(`{}`)
		}
		if _, err := db.ExecContext(txCtx, `
			INSERT INTO practice_attempts (id, user_id, assignment_id, question_type, question_id, prompt_context, user_response, is_correct, score, time_spent_sec, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
		`, attempt.ID, attempt.UserID, assignmentID, attempt.QuestionType, attempt.QuestionID, attempt.PromptContext, userResp, attempt.IsCorrect, attempt.Score, attempt.TimeSpentSec); err != nil {
			return err
		}
		if _, err := db.ExecContext(txCtx, `
			UPDATE practice_assignments SET consumed_at = NOW(), attempt_id = NULLIF($3, '')::uuid
			WHERE id = $1 AND user_id = $2 AND consumed_at IS NULL
		`, assignmentID, userID, attempt.ID); err != nil {
			return err
		}
		return nil
	})
}

func (r *StudyRepo) RecordPracticeAttempt(ctx context.Context, attempt *models.PracticeAttempt) error {
	userResp := attempt.UserResponse
	if len(userResp) == 0 {
		userResp = []byte(`{}`)
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO practice_attempts (id, user_id, assignment_id, question_type, question_id, prompt_context, user_response, is_correct, score, time_spent_sec, created_at)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10, NOW())
	`, attempt.ID, attempt.UserID, attempt.AssignmentID, attempt.QuestionType, attempt.QuestionID, attempt.PromptContext, userResp, attempt.IsCorrect, attempt.Score, attempt.TimeSpentSec)
	return err
}

func (r *StudyRepo) CountPracticeAttemptsSince(ctx context.Context, userID string, since time.Time, questionTypes []string) (int, error) {
	query := `SELECT COUNT(*) FROM practice_attempts WHERE user_id = $1 AND created_at >= $2`
	args := []interface{}{userID, since}
	if len(questionTypes) > 0 {
		query += ` AND question_type = ANY($3)`
		args = append(args, pq.Array(questionTypes))
	}
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

func (r *StudyRepo) GetPracticeAttempts(ctx context.Context, userID, questionType string, limit int) ([]models.PracticeAttempt, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, user_id, COALESCE(assignment_id, ''), question_type, COALESCE(question_id, ''), prompt_context, user_response, is_correct, score, time_spent_sec, created_at
		FROM practice_attempts
		WHERE user_id = $1
	`
	args := []interface{}{userID}
	if questionType != "" {
		query += " AND question_type = $2"
		args = append(args, questionType)
		query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", len(args)+1)
	} else {
		query += " ORDER BY created_at DESC LIMIT $2"
	}
	args = append(args, limit)

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var attempts []models.PracticeAttempt
	for rows.Next() {
		var att models.PracticeAttempt
		if err := rows.Scan(
			&att.ID, &att.UserID, &att.AssignmentID, &att.QuestionType, &att.QuestionID, &att.PromptContext,
			&att.UserResponse, &att.IsCorrect, &att.Score, &att.TimeSpentSec, &att.CreatedAt,
		); err != nil {
			return nil, err
		}
		attempts = append(attempts, att)
	}
	return attempts, rows.Err()
}

func (r *StudyRepo) RecordTypingAttempt(ctx context.Context, attempt *models.TypingAttempt) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO typing_attempts (id, user_id, wpm, accuracy, mode, duration_sec, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`, attempt.ID, attempt.UserID, attempt.WPM, attempt.Accuracy, attempt.Mode, attempt.DurationSec)
	return err
}

func (r *StudyRepo) GetTypingAttempts(ctx context.Context, userID string, limit int) ([]models.TypingAttempt, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, wpm, accuracy, mode, duration_sec, created_at
		FROM typing_attempts
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var attempts []models.TypingAttempt
	for rows.Next() {
		var att models.TypingAttempt
		if err := rows.Scan(&att.ID, &att.UserID, &att.WPM, &att.Accuracy, &att.Mode, &att.DurationSec, &att.CreatedAt); err != nil {
			return nil, err
		}
		attempts = append(attempts, att)
	}
	return attempts, rows.Err()
}

func (r *StudyRepo) GetBestTypingWPM(ctx context.Context, userID string) (int, error) {
	var best int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT COALESCE(MAX(wpm), 0) FROM typing_attempts WHERE user_id = $1
	`, userID).Scan(&best)
	return best, err
}

func (r *StudyRepo) UpdateSkillMastery(ctx context.Context, userID, skill string, score float64) error {
	query := `
		INSERT INTO user_skill_mastery (user_id, skill, mastery_score, attempts_count, updated_at)
		VALUES ($1, $2, $3, 1, NOW())
		ON CONFLICT (user_id, skill) DO UPDATE SET
			mastery_score = (user_skill_mastery.mastery_score * user_skill_mastery.attempts_count + EXCLUDED.mastery_score) / (user_skill_mastery.attempts_count + 1),
			attempts_count = user_skill_mastery.attempts_count + 1,
			updated_at = NOW()
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query, userID, skill, score)
	return err
}

func (r *StudyRepo) GetSkillMastery(ctx context.Context, userID string) (map[string]models.UserSkillMastery, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT user_id, skill, mastery_score, attempts_count, updated_at
		FROM user_skill_mastery
		WHERE user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]models.UserSkillMastery)
	for rows.Next() {
		var m models.UserSkillMastery
		if err := rows.Scan(&m.UserID, &m.Skill, &m.MasteryScore, &m.AttemptsCount, &m.UpdatedAt); err != nil {
			return nil, err
		}
		res[m.Skill] = m
	}
	return res, rows.Err()
}

// --- Vocabulary ---

type VocabularyRepo struct{ db *sql.DB }

func (r *VocabularyRepo) List(ctx context.Context, search, level, source string, limit, offset int) ([]models.VocabularyEntry, error) {
	if limit <= 0 {
		limit = 50
	} else if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	query := `
		SELECT id, word, COALESCE(ipa, ''), COALESCE(pos, ''), COALESCE(level, ''), meaning_ru,
		       definition_en, COALESCE(example, ''), COALESCE(collocations, '[]'::jsonb), COALESCE(source, ''),
		       COALESCE(source_url, ''), status, COALESCE(version, ''), reviewed_at
		FROM vocabulary_entries
		WHERE status = 'published'
	`
	args := []interface{}{}
	idx := 1
	if search != "" {
		query += fmt.Sprintf(` AND (LOWER(word) LIKE $%d ESCAPE '\' OR LOWER(meaning_ru) LIKE $%d ESCAPE '\' OR LOWER(definition_en) LIKE $%d ESCAPE '\')`, idx, idx, idx)
		pattern := "%" + escapeLike(strings.ToLower(search)) + "%"
		args = append(args, pattern)
		idx++
	}
	if level != "" && level != "ALL" {
		query += fmt.Sprintf(" AND level = $%d", idx)
		args = append(args, level)
		idx++
	}
	if prefix := vocabularySourcePrefix(source); prefix != "" {
		query += fmt.Sprintf(" AND source LIKE $%d", idx)
		args = append(args, prefix+"%")
		idx++
	}
	query += " ORDER BY LOWER(word) ASC"
	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", idx, idx+1)
	args = append(args, limit, offset)

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []models.VocabularyEntry{}
	for rows.Next() {
		var entry models.VocabularyEntry
		var collocations []byte
		var reviewedAt sql.NullTime
		if err := rows.Scan(
			&entry.ID, &entry.Word, &entry.IPA, &entry.PartOfSpeech, &entry.Level,
			&entry.MeaningRu, &entry.DefinitionEn, &entry.Example, &collocations,
			&entry.Source, &entry.SourceURL, &entry.Status, &entry.Version, &reviewedAt,
		); err != nil {
			return nil, err
		}
		if reviewedAt.Valid {
			entry.ReviewedAt = reviewedAt.Time
		}
		_ = json.Unmarshal(collocations, &entry.Collocations)
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (r *VocabularyRepo) GetByID(ctx context.Context, id string) (*models.VocabularyEntry, error) {
	query := `
		SELECT id, word, COALESCE(ipa, ''), COALESCE(pos, ''), COALESCE(level, ''), meaning_ru,
		       definition_en, COALESCE(example, ''), COALESCE(collocations, '[]'::jsonb), COALESCE(source, ''),
		       COALESCE(source_url, ''), status, COALESCE(version, ''), reviewed_at
		FROM vocabulary_entries
		WHERE id = $1 AND status = 'published'
	`
	var entry models.VocabularyEntry
	var collocations []byte
	var reviewedAt sql.NullTime
	if err := execer(ctx, r.db).QueryRowContext(ctx, query, id).Scan(
		&entry.ID, &entry.Word, &entry.IPA, &entry.PartOfSpeech, &entry.Level,
		&entry.MeaningRu, &entry.DefinitionEn, &entry.Example, &collocations,
		&entry.Source, &entry.SourceURL, &entry.Status, &entry.Version, &reviewedAt,
	); err != nil {
		return nil, err
	}
	if reviewedAt.Valid {
		entry.ReviewedAt = reviewedAt.Time
	}
	_ = json.Unmarshal(collocations, &entry.Collocations)
	return &entry, nil
}

func (r *VocabularyRepo) ListAll(ctx context.Context) ([]models.VocabularyEntry, error) {
	query := `
		SELECT id, word, COALESCE(ipa, ''), COALESCE(pos, ''), COALESCE(level, ''), meaning_ru,
		       definition_en, COALESCE(example, ''), COALESCE(collocations, '[]'::jsonb), COALESCE(source, ''),
		       COALESCE(source_url, ''), status, COALESCE(version, ''), reviewed_at
		FROM vocabulary_entries
		ORDER BY status ASC, word ASC
	`
	rows, err := execer(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []models.VocabularyEntry{}
	for rows.Next() {
		var entry models.VocabularyEntry
		var collocations []byte
		var reviewedAt sql.NullTime
		if err := rows.Scan(&entry.ID, &entry.Word, &entry.IPA, &entry.PartOfSpeech, &entry.Level,
			&entry.MeaningRu, &entry.DefinitionEn, &entry.Example, &collocations,
			&entry.Source, &entry.SourceURL, &entry.Status, &entry.Version, &reviewedAt); err != nil {
			return nil, err
		}
		if reviewedAt.Valid {
			entry.ReviewedAt = reviewedAt.Time
		}
		_ = json.Unmarshal(collocations, &entry.Collocations)
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (r *VocabularyRepo) UpdateStatus(ctx context.Context, id, status string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE vocabulary_entries SET status = $1, reviewed_at = NOW() WHERE id = $2`, status, id)
	return err
}

func (r *VocabularyRepo) CountFiltered(ctx context.Context, search, level, source string) (int, error) {
	query := `SELECT COUNT(*) FROM vocabulary_entries WHERE status = 'published'`
	args := []interface{}{}
	idx := 1
	if search != "" {
		query += fmt.Sprintf(` AND (LOWER(word) LIKE $%d ESCAPE '\' OR LOWER(meaning_ru) LIKE $%d ESCAPE '\' OR LOWER(definition_en) LIKE $%d ESCAPE '\')`, idx, idx, idx)
		args = append(args, "%"+escapeLike(strings.ToLower(search))+"%")
		idx++
	}
	if level != "" && level != "ALL" {
		query += fmt.Sprintf(" AND level = $%d", idx)
		args = append(args, level)
		idx++
	}
	if prefix := vocabularySourcePrefix(source); prefix != "" {
		query += fmt.Sprintf(" AND source LIKE $%d", idx)
		args = append(args, prefix+"%")
		idx++
	}
	var count int
	err := execer(ctx, r.db).QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

func vocabularySourcePrefix(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "awl":
		return "Academic Word List"
	case "course":
		return "Course vocabulary"
	case "b1":
		return "DET B1 core"
	default:
		return ""
	}
}

// --- OAuth transactions ---

type OAuthTransactionRepo struct{ db *sql.DB }

func (r *OAuthTransactionRepo) Create(ctx context.Context, transaction *models.OAuthTransaction) error {
	query := `
		INSERT INTO oauth_transactions
			(id, state_hash, nonce, pkce_verifier, provider, action, redirect_uri, user_id, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, $9, $10)
	`
	_, err := execer(ctx, r.db).ExecContext(ctx, query,
		transaction.ID, transaction.StateHash, transaction.Nonce, transaction.PKCEVerifier,
		transaction.Provider, transaction.Action, transaction.RedirectURI, transaction.UserID,
		transaction.ExpiresAt, transaction.CreatedAt,
	)
	return err
}

func (r *OAuthTransactionRepo) Consume(ctx context.Context, stateHash, provider string) (*models.OAuthTransaction, error) {
	query := `
		UPDATE oauth_transactions
		SET consumed_at = NOW()
		WHERE state_hash = $1
		  AND provider = $2
		  AND consumed_at IS NULL
		  AND expires_at > NOW()
		RETURNING id, state_hash, nonce, pkce_verifier, provider, action, redirect_uri,
		          COALESCE(user_id::text, ''), expires_at, consumed_at, created_at
	`
	var transaction models.OAuthTransaction
	err := execer(ctx, r.db).QueryRowContext(ctx, query, stateHash, provider).Scan(
		&transaction.ID, &transaction.StateHash, &transaction.Nonce, &transaction.PKCEVerifier,
		&transaction.Provider, &transaction.Action, &transaction.RedirectURI,
		&transaction.UserID, &transaction.ExpiresAt, &transaction.ConsumedAt, &transaction.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &transaction, nil
}

func (r *OAuthTransactionRepo) CleanupExpired(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM oauth_transactions WHERE expires_at < NOW() - INTERVAL '1 hour'`)
	return err
}

func envOrDefaultMode(mode string) string {
	if mode == "" {
		return "full"
	}
	return mode
}

// --- Refresh tokens ---

type RefreshTokenRepo struct{ db *sql.DB }

func (r *RefreshTokenRepo) Create(ctx context.Context, token *models.RefreshToken) error {
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO refresh_tokens (id, user_id, token_hash, user_agent, ip_prefix, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, token.ID, token.UserID, token.TokenHash, token.UserAgent, token.IPPrefix, token.ExpiresAt, token.CreatedAt)
	return err
}

func (r *RefreshTokenRepo) GetActiveByHash(ctx context.Context, tokenHash string) (*models.RefreshToken, error) {
	var token models.RefreshToken
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, user_id, token_hash, COALESCE(user_agent, ''), COALESCE(ip_prefix, ''), expires_at, revoked_at, created_at
		FROM refresh_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()
	`, tokenHash).Scan(&token.ID, &token.UserID, &token.TokenHash, &token.UserAgent, &token.IPPrefix, &token.ExpiresAt, &token.RevokedAt, &token.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func (r *RefreshTokenRepo) GetByHash(ctx context.Context, tokenHash string) (*models.RefreshToken, error) {
	var token models.RefreshToken
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT id, user_id, token_hash, COALESCE(user_agent, ''), COALESCE(ip_prefix, ''), expires_at, revoked_at, created_at
		FROM refresh_tokens WHERE token_hash = $1
	`, tokenHash).Scan(&token.ID, &token.UserID, &token.TokenHash, &token.UserAgent, &token.IPPrefix, &token.ExpiresAt, &token.RevokedAt, &token.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func (r *RefreshTokenRepo) Claim(ctx context.Context, tokenHash string) (*models.RefreshToken, error) {
	var token models.RefreshToken
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		UPDATE refresh_tokens
		SET revoked_at = NOW()
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()
		RETURNING id, user_id, token_hash, COALESCE(user_agent, ''), COALESCE(ip_prefix, ''), expires_at, revoked_at, created_at
	`, tokenHash).Scan(&token.ID, &token.UserID, &token.TokenHash, &token.UserAgent, &token.IPPrefix, &token.ExpiresAt, &token.RevokedAt, &token.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func (r *RefreshTokenRepo) Revoke(ctx context.Context, tokenHash string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = COALESCE(revoked_at, NOW()) WHERE token_hash = $1`, tokenHash)
	return err
}

func (r *RefreshTokenRepo) RevokeAllForUser(ctx context.Context, userID string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

func (r *RefreshTokenRepo) ListActiveForUser(ctx context.Context, userID string) ([]models.RefreshToken, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, token_hash, COALESCE(user_agent, ''), COALESCE(ip_prefix, ''), expires_at, created_at
		FROM refresh_tokens
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
		ORDER BY created_at DESC
		LIMIT 50
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []models.RefreshToken
	for rows.Next() {
		var tok models.RefreshToken
		if err := rows.Scan(&tok.ID, &tok.UserID, &tok.TokenHash, &tok.UserAgent, &tok.IPPrefix, &tok.ExpiresAt, &tok.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, tok)
	}
	return list, rows.Err()
}

func (r *RefreshTokenRepo) RevokeByID(ctx context.Context, userID, tokenID string) error {
	res, err := execer(ctx, r.db).ExecContext(ctx, `
		UPDATE refresh_tokens SET revoked_at = COALESCE(revoked_at, NOW())
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, tokenID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("session not found or already revoked")
	}
	return nil
}

// --- Daily limit counters ---

// LimitRepo implements repository.LimitRepository on top of
// daily_limit_counters. The counter is incremented in a single statement so
// two concurrent requests cannot both pass the last slot.
type LimitRepo struct {
	db        *sql.DB
	lastPurge atomic.Int64
}

const limitPurgeInterval = 6 * time.Hour

func (r *LimitRepo) ConsumeDaily(ctx context.Context, scope, subject string, windowStart time.Time, limit int) (int, bool, error) {
	if limit <= 0 || scope == "" || subject == "" {
		return 0, true, nil
	}
	day := windowStart.UTC().Format("2006-01-02")

	var used int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		INSERT INTO daily_limit_counters (scope, subject, window_start, used, updated_at)
		VALUES ($1, $2, $3::date, 1, NOW())
		ON CONFLICT (scope, subject, window_start) DO UPDATE
		SET used = daily_limit_counters.used + 1, updated_at = NOW()
		WHERE daily_limit_counters.used < $4
		RETURNING used
	`, scope, subject, day, limit).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		// The WHERE clause rejected the increment: the daily cap is reached.
		if selErr := execer(ctx, r.db).QueryRowContext(ctx, `
			SELECT used FROM daily_limit_counters
			WHERE scope = $1 AND subject = $2 AND window_start = $3::date
		`, scope, subject, day).Scan(&used); selErr != nil && !errors.Is(selErr, sql.ErrNoRows) {
			return 0, false, selErr
		}
		r.purgeIfDue()
		return used, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	r.purgeIfDue()
	return used, true, nil
}

func (r *LimitRepo) RefundDaily(ctx context.Context, scope, subject string, windowStart time.Time) error {
	if scope == "" || subject == "" {
		return nil
	}
	day := windowStart.UTC().Format("2006-01-02")
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		UPDATE daily_limit_counters
		SET used = GREATEST(0, used - 1), updated_at = NOW()
		WHERE scope = $1 AND subject = $2 AND window_start = $3::date
	`, scope, subject, day)
	return err
}

func (r *LimitRepo) ConsumeWindow(ctx context.Context, bucket, subject string, windowStart time.Time, limit int) (int, bool, error) {
	if limit <= 0 || bucket == "" || subject == "" {
		return 0, true, nil
	}
	var used int
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		INSERT INTO rate_limit_counters (bucket, subject, window_start, used, updated_at)
		VALUES ($1, $2, $3, 1, NOW())
		ON CONFLICT (bucket, subject, window_start) DO UPDATE
		SET used = rate_limit_counters.used + 1, updated_at = NOW()
		WHERE rate_limit_counters.used < $4
		RETURNING used
	`, bucket, subject, windowStart.UTC(), limit).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		if selErr := execer(ctx, r.db).QueryRowContext(ctx, `
			SELECT used FROM rate_limit_counters
			WHERE bucket = $1 AND subject = $2 AND window_start = $3
		`, bucket, subject, windowStart.UTC()).Scan(&used); selErr != nil && !errors.Is(selErr, sql.ErrNoRows) {
			return 0, false, selErr
		}
		return used, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return used, true, nil
}

func (r *LimitRepo) PurgeDailyBefore(ctx context.Context, before time.Time) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `DELETE FROM daily_limit_counters WHERE window_start < $1::date`, before.UTC().Format("2006-01-02"))
	return err
}

// purgeIfDue removes old windows at most once every six hours. It runs on the
// request path but is bounded and uses the window_start index.
func (r *LimitRepo) purgeIfDue() {
	now := time.Now().Unix()
	last := r.lastPurge.Load()
	if now-last < int64(limitPurgeInterval.Seconds()) || !r.lastPurge.CompareAndSwap(last, now) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = r.PurgeDailyBefore(ctx, time.Now().UTC().AddDate(0, 0, -7))
}

func (r *UserRepo) GetEmailDigestEnabled(ctx context.Context, userID string) (bool, error) {
	var enabled bool
	err := execer(ctx, r.db).QueryRowContext(ctx, `SELECT digest_enabled FROM email_preferences WHERE user_id = $1`, userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (r *UserRepo) SetEmailDigestEnabled(ctx context.Context, userID string, enabled bool) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO email_preferences (user_id, digest_enabled, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (user_id) DO UPDATE SET digest_enabled = EXCLUDED.digest_enabled, updated_at = NOW()
	`, userID, enabled)
	return err
}

func (r *UserRepo) GetEmailPreferences(ctx context.Context, userID string) (*models.EmailPreferences, error) {
	prefs := &models.EmailPreferences{
		DigestEnabled:      true,
		ReminderEnabled:    true,
		StreakAlertEnabled: true,
		PreferredHour:      19,
	}
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT digest_enabled, reminder_enabled, streak_alert_enabled, preferred_hour
		FROM email_preferences
		WHERE user_id = $1
	`, userID).Scan(&prefs.DigestEnabled, &prefs.ReminderEnabled, &prefs.StreakAlertEnabled, &prefs.PreferredHour)
	if errors.Is(err, sql.ErrNoRows) {
		return prefs, nil
	}
	if err != nil {
		return nil, err
	}
	return prefs, nil
}

func (r *UserRepo) SaveEmailPreferences(ctx context.Context, userID string, prefs *models.EmailPreferences) error {
	if prefs == nil {
		return nil
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO email_preferences (user_id, digest_enabled, reminder_enabled, streak_alert_enabled, preferred_hour, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			digest_enabled = EXCLUDED.digest_enabled,
			reminder_enabled = EXCLUDED.reminder_enabled,
			streak_alert_enabled = EXCLUDED.streak_alert_enabled,
			preferred_hour = EXCLUDED.preferred_hour,
			updated_at = NOW()
	`, userID, prefs.DigestEnabled, prefs.ReminderEnabled, prefs.StreakAlertEnabled, prefs.PreferredHour)
	return err
}

func (r *TheoryRepo) ListCatalog(ctx context.Context) ([]models.TheoryCatalogLesson, error) {
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, number, slug, title_ru, title_en, category, category_label_ru,
		       category_label_en, format, scoring, time_limit, rules, strategy_steps,
		       COALESCE(formula, ''), examples, pitfalls, is_trackable,
		       publish_status, version, updated_at
		FROM theory_lessons
		WHERE publish_status = 'published'
		ORDER BY number
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lessons := []models.TheoryCatalogLesson{}
	for rows.Next() {
		var lesson models.TheoryCatalogLesson
		if err := rows.Scan(
			&lesson.ID, &lesson.Number, &lesson.Slug, &lesson.TitleRu, &lesson.TitleEn,
			&lesson.Category, &lesson.CategoryLabelRu, &lesson.CategoryLabelEn,
			&lesson.Format, &lesson.Scoring, &lesson.TimeLimit, &lesson.Rules,
			&lesson.StrategySteps, &lesson.Formula, &lesson.Examples, &lesson.Pitfalls,
			&lesson.IsTrackable, &lesson.PublishStatus, &lesson.Version, &lesson.UpdatedAt,
		); err != nil {
			return nil, err
		}
		lessons = append(lessons, lesson)
	}
	return lessons, rows.Err()
}

func (r *UserRepo) GetCalibrationConsent(ctx context.Context, userID string) (*models.CalibrationConsent, error) {
	var consent models.CalibrationConsent
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT user_id, consent_version, granted_at, revoked_at
		FROM calibration_consents WHERE user_id = $1
	`, userID).Scan(&consent.UserID, &consent.ConsentVersion, &consent.GrantedAt, &consent.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &models.CalibrationConsent{UserID: userID}, nil
	}
	if err != nil {
		return nil, err
	}
	return &consent, nil
}

func (r *UserRepo) SetCalibrationConsent(ctx context.Context, userID string, enabled bool, version string) error {
	if enabled {
		_, err := execer(ctx, r.db).ExecContext(ctx, `
			INSERT INTO calibration_consents (user_id, consent_version, granted_at, revoked_at)
			VALUES ($1, $2, NOW(), NULL)
			ON CONFLICT (user_id) DO UPDATE SET consent_version = EXCLUDED.consent_version,
				granted_at = NOW(), revoked_at = NULL
		`, userID, version)
		return err
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO calibration_consents (user_id, consent_version, granted_at, revoked_at)
		VALUES ($1, $2, NOW(), NOW())
		ON CONFLICT (user_id) DO UPDATE SET revoked_at = NOW(), consent_version = EXCLUDED.consent_version
	`, userID, version)
	return err
}

func (r *UserRepo) RecordAdminAudit(ctx context.Context, actorID, action, targetID, ip string) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO admin_audit (actor_id, action, target_id, ip)
		VALUES (NULLIF($1, '')::uuid, $2, NULLIF($3, '')::uuid, $4)
	`, actorID, action, targetID, ip)
	return err
}

// TopMockLeaderboard fetches the top users ordered by best completed mock score
// in a single SQL query instead of N+1 per-user session lookups.
func (r *SessionRepo) TopMockLeaderboard(ctx context.Context, limit int) ([]repository.LeaderboardUserScore, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT u.id::text, COALESCE(u.name, ''), COALESCE(u.avatar_url, ''), COALESCE(MAX(ts.overall_score), 0) AS best_score
		FROM users u
		LEFT JOIN test_sessions ts
		       ON ts.user_id = u.id
		      AND ts.status = 'COMPLETED'
		GROUP BY u.id, u.name, u.avatar_url, u.created_at
		ORDER BY best_score DESC, u.created_at ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]repository.LeaderboardUserScore, 0, limit)
	for rows.Next() {
		var row repository.LeaderboardUserScore
		if err := rows.Scan(&row.UserID, &row.Name, &row.AvatarURL, &row.BestScore); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// CleanupExpiredData removes expired tokens, stale unconsumed assignments, and
// old counter windows to keep database growth bounded.
func (s *PostgresStorage) CleanupExpiredData(ctx context.Context) (int64, error) {
	queries := []string{
		`DELETE FROM refresh_tokens WHERE expires_at < NOW() - INTERVAL '7 days'`,
		`DELETE FROM oauth_transactions WHERE expires_at < NOW()`,
		`DELETE FROM password_reset_tokens WHERE expires_at < NOW()`,
		`DELETE FROM practice_assignments WHERE consumed_at IS NULL AND created_at < NOW() - INTERVAL '48 hours'`,
		`DELETE FROM rate_limit_counters WHERE window_start < NOW() - INTERVAL '2 days'`,
		`DELETE FROM daily_limit_counters WHERE window_start < (NOW() AT TIME ZONE 'UTC')::date - 7`,
	}
	var total int64
	for _, query := range queries {
		res, err := s.db.ExecContext(ctx, query)
		if err != nil {
			return total, err
		}
		if affected, affErr := res.RowsAffected(); affErr == nil {
			total += affected
		}
	}
	return total, nil
}

// escapeLike escapes SQL LIKE metacharacters so user search input is matched literally.
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
