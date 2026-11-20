package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"

	"github.com/google/uuid"
)

var (
	ErrCohortNotFound     = errors.New("cohort not found")
	ErrCohortForbidden    = errors.New("forbidden cohort access")
	ErrEvaluationNotFound = errors.New("evaluation not found")
	ErrInvalidCohortInput = errors.New("invalid cohort input")
)

type CohortService struct {
	storage repository.Storage
}

func NewCohortService(storage repository.Storage) *CohortService {
	return &CohortService{storage: storage}
}

func canAccessTeacherCohort(cohort *models.Cohort, actorID, actorRole string) bool {
	if cohort == nil || actorID == "" {
		return false
	}
	if cohort.TeacherID == actorID {
		return true
	}
	return actorRole == "admin" || actorRole == "superadmin"
}

func generateJoinCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 6)
	max := big.NewInt(int64(len(alphabet)))
	for i := range buf {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return "DET-" + string(buf), nil
}

func (s *CohortService) CreateCohort(ctx context.Context, teacherID string, req models.CreateCohortRequest) (*models.Cohort, error) {
	name := strings.TrimSpace(req.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 120 {
		return nil, fmt.Errorf("%w: cohort name must be between 2 and 120 characters", ErrInvalidCohortInput)
	}
	code, err := generateJoinCode()
	if err != nil {
		return nil, err
	}
	cohort := &models.Cohort{
		ID:          uuid.NewString(),
		TeacherID:   teacherID,
		Name:        name,
		JoinCode:    code,
		Description: strings.TrimSpace(req.Description),
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.storage.Cohorts().CreateCohort(ctx, cohort); err != nil {
		return nil, err
	}
	return cohort, nil
}

func (s *CohortService) ListTeacherCohorts(ctx context.Context, teacherID string) ([]models.CohortSummary, error) {
	items, err := s.storage.Cohorts().ListCohortsByTeacher(ctx, teacherID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []models.CohortSummary{}
	}
	return items, nil
}

func (s *CohortService) GetCohortWorkspace(ctx context.Context, actorID, actorRole, cohortID string) (*models.CohortWorkspace, error) {
	cohort, err := s.storage.Cohorts().GetCohortByID(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	if cohort == nil {
		return nil, ErrCohortNotFound
	}
	if !canAccessTeacherCohort(cohort, actorID, actorRole) {
		return nil, ErrCohortForbidden
	}
	students, err := s.storage.Cohorts().ListCohortStudents(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	if students == nil {
		students = []models.CohortStudentProgress{}
	}
	assignments, err := s.storage.Cohorts().ListCohortAssignments(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	if assignments == nil {
		assignments = []models.CohortAssignment{}
	}
	reviews, err := s.storage.Cohorts().ListCohortEvaluationsForReview(ctx, cohortID, 40)
	if err != nil {
		return nil, err
	}
	if reviews == nil {
		reviews = []models.TeacherReviewItem{}
	}

	summaries, err := s.storage.Cohorts().ListCohortsByTeacher(ctx, cohort.TeacherID)
	if err != nil {
		return nil, err
	}
	summary := models.CohortSummary{
		Cohort:          *cohort,
		StudentCount:    len(students),
		AssignmentCount: len(assignments),
	}
	for _, item := range summaries {
		if item.ID == cohort.ID {
			summary = item
			break
		}
	}

	return &models.CohortWorkspace{
		Cohort:      summary,
		Students:    students,
		Assignments: assignments,
		Reviews:     reviews,
	}, nil
}

func (s *CohortService) CreateAssignment(ctx context.Context, actorID, actorRole, cohortID string, req models.CreateCohortAssignmentRequest) (*models.CohortAssignment, error) {
	cohort, err := s.storage.Cohorts().GetCohortByID(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	if cohort == nil {
		return nil, ErrCohortNotFound
	}
	if !canAccessTeacherCohort(cohort, actorID, actorRole) {
		return nil, ErrCohortForbidden
	}
	title := strings.TrimSpace(req.Title)
	if len([]rune(title)) < 2 || len([]rune(title)) > 180 {
		return nil, fmt.Errorf("%w: assignment title must be between 2 and 180 characters", ErrInvalidCohortInput)
	}
	taskType := strings.TrimSpace(req.TaskType)
	switch taskType {
	case "practice", "mock", "writing", "speaking", "vocabulary", "theory":
	default:
		taskType = "practice"
	}
	assignment := &models.CohortAssignment{
		ID:           uuid.NewString(),
		CohortID:     cohort.ID,
		Title:        title,
		TaskType:     taskType,
		DueDate:      strings.TrimSpace(req.DueDate),
		Instructions: strings.TrimSpace(req.Instructions),
		CreatedAt:    time.Now().UTC(),
	}
	if err := s.storage.Cohorts().CreateCohortAssignment(ctx, assignment); err != nil {
		return nil, err
	}
	return assignment, nil
}

func (s *CohortService) ReviewEvaluation(ctx context.Context, actorID, actorRole, evaluationID string, req models.ReviewEvaluationRequest) (*models.TeacherEvaluationNote, error) {
	studentID, err := s.storage.Cohorts().GetEvaluationOwner(ctx, evaluationID)
	if err != nil {
		return nil, err
	}
	if studentID == "" {
		return nil, ErrEvaluationNotFound
	}
	if actorRole != "admin" && actorRole != "superadmin" {
		allowed, checkErr := s.storage.Cohorts().IsStudentInTeacherCohort(ctx, actorID, studentID)
		if checkErr != nil {
			return nil, checkErr
		}
		if !allowed {
			return nil, ErrCohortForbidden
		}
	}
	if req.OverrideScore != nil && (*req.OverrideScore < 10 || *req.OverrideScore > 160) {
		return nil, fmt.Errorf("%w: overrideScore must be between 10 and 160", ErrInvalidCohortInput)
	}
	comment := strings.TrimSpace(req.Comment)
	if req.OverrideScore == nil && comment == "" {
		return nil, fmt.Errorf("%w: overrideScore or comment is required", ErrInvalidCohortInput)
	}
	note := &models.TeacherEvaluationNote{
		ID:            uuid.NewString(),
		EvaluationID:  evaluationID,
		TeacherID:     actorID,
		OverrideScore: req.OverrideScore,
		Comment:       comment,
	}
	if err := s.storage.Cohorts().UpsertTeacherEvaluationNote(ctx, note); err != nil {
		return nil, err
	}
	return note, nil
}

func (s *CohortService) JoinCohort(ctx context.Context, studentID, joinCode string) (*models.Cohort, error) {
	trimmed := strings.TrimSpace(joinCode)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: joinCode is required", ErrInvalidCohortInput)
	}
	cohort, err := s.storage.Cohorts().GetCohortByJoinCode(ctx, trimmed)
	if err != nil {
		return nil, err
	}
	if cohort == nil {
		return nil, ErrCohortNotFound
	}
	if err := s.storage.Cohorts().AddCohortMember(ctx, cohort.ID, studentID); err != nil {
		return nil, err
	}
	return cohort, nil
}

func (s *CohortService) ListStudentCohorts(ctx context.Context, studentID string) ([]models.StudentCohortView, error) {
	views, err := s.storage.Cohorts().ListStudentCohorts(ctx, studentID)
	if err != nil {
		return nil, err
	}
	if views == nil {
		views = []models.StudentCohortView{}
	}
	return views, nil
}
