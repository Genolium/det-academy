package memory

import (
	"context"
	"det-academy-backend/internal/models"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type cohortMemoryRepo struct{ s *MemoryStorage }

func (r *cohortMemoryRepo) CreateCohort(_ context.Context, cohort *models.Cohort) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if cohort.ID == "" {
		cohort.ID = uuid.NewString()
	}
	if cohort.CreatedAt.IsZero() {
		cohort.CreatedAt = time.Now().UTC()
	}
	cp := *cohort
	r.s.cohorts[cp.ID] = &cp
	return nil
}

func (r *cohortMemoryRepo) ListCohortsByTeacher(_ context.Context, teacherID string) ([]models.CohortSummary, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	cutoff := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02")
	var out []models.CohortSummary
	for _, c := range r.s.cohorts {
		if c.TeacherID != teacherID {
			continue
		}
		summary := models.CohortSummary{
			Cohort:          *c,
			StudentCount:    len(r.s.cohortMembers[c.ID]),
			AssignmentCount: len(r.s.cohortAssignments[c.ID]),
		}
		scoreSum := 0
		scoreCount := 0
		for studentID := range r.s.cohortMembers[c.ID] {
			activeWeek := false
			for day, ok := range r.s.activity[studentID] {
				if ok && day >= cutoff {
					activeWeek = true
					break
				}
			}
			if activeWeek {
				summary.ActiveWeekCount++
			}
			var latestScore *int
			var latestAt time.Time
			for _, sess := range r.s.sessions {
				if sess.UserID != studentID || sess.Status != "COMPLETED" || sess.OverallScore == nil {
					continue
				}
				ts := sess.CreatedAt
				if sess.CompletedAt != nil {
					ts = *sess.CompletedAt
				}
				if latestScore == nil || ts.After(latestAt) {
					v := *sess.OverallScore
					latestScore = &v
					latestAt = ts
				}
			}
			if latestScore != nil {
				scoreSum += *latestScore
				scoreCount++
			}
		}
		if scoreCount > 0 {
			avg := int(math.Round(float64(scoreSum) / float64(scoreCount)))
			summary.AverageScore = &avg
		}
		out = append(out, summary)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (r *cohortMemoryRepo) GetCohortByID(_ context.Context, id string) (*models.Cohort, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	c, ok := r.s.cohorts[id]
	if !ok {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}

func (r *cohortMemoryRepo) GetCohortByJoinCode(_ context.Context, joinCode string) (*models.Cohort, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	target := strings.ToUpper(strings.TrimSpace(joinCode))
	for _, c := range r.s.cohorts {
		if strings.ToUpper(c.JoinCode) == target {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *cohortMemoryRepo) AddCohortMember(_ context.Context, cohortID, studentID string) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.s.cohortMembers[cohortID] == nil {
		r.s.cohortMembers[cohortID] = make(map[string]time.Time)
	}
	if _, exists := r.s.cohortMembers[cohortID][studentID]; !exists {
		r.s.cohortMembers[cohortID][studentID] = time.Now().UTC()
	}
	return nil
}

func (r *cohortMemoryRepo) IsStudentInTeacherCohort(_ context.Context, teacherID, studentID string) (bool, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	for _, c := range r.s.cohorts {
		if c.TeacherID == teacherID {
			if _, ok := r.s.cohortMembers[c.ID][studentID]; ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func (r *cohortMemoryRepo) ListCohortStudents(_ context.Context, cohortID string) ([]models.CohortStudentProgress, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var out []models.CohortStudentProgress
	for studentID, joinedAt := range r.s.cohortMembers[cohortID] {
		u := r.s.users[studentID]
		if u == nil {
			continue
		}
		var latestScore *int
		var latestAt time.Time
		completedTests := 0
		for _, sess := range r.s.sessions {
			if sess.UserID != studentID || sess.Status != "COMPLETED" {
				continue
			}
			completedTests++
			if sess.OverallScore != nil {
				ts := sess.CreatedAt
				if sess.CompletedAt != nil {
					ts = *sess.CompletedAt
				}
				if latestScore == nil || ts.After(latestAt) {
					v := *sess.OverallScore
					latestScore = &v
					latestAt = ts
				}
			}
		}
		streak := 0
		if st := r.s.srsStats[studentID]; st != nil {
			streak = st.StreakDays
		}
		lastDay := ""
		for day, ok := range r.s.activity[studentID] {
			if ok && day > lastDay {
				lastDay = day
			}
		}
		daysSince := int(math.Floor(today.Sub(joinedAt.UTC().Truncate(24*time.Hour)).Hours() / 24))
		if lastDay != "" {
			if parsed, err := time.Parse("2006-01-02", lastDay); err == nil {
				daysSince = int(math.Floor(today.Sub(parsed).Hours() / 24))
			}
		}
		if daysSince < 0 {
			daysSince = 0
		}
		out = append(out, models.CohortStudentProgress{
			StudentID:       studentID,
			Name:            u.Name,
			Email:           u.Email,
			JoinedAt:        joinedAt,
			LatestScore:     latestScore,
			CompletedTests:  completedTests,
			CurrentStreak:   streak,
			DaysSinceActive: daysSince,
			AtRisk:          daysSince >= 7 || completedTests == 0,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].JoinedAt.After(out[j].JoinedAt)
	})
	return out, nil
}

func (r *cohortMemoryRepo) CreateCohortAssignment(_ context.Context, a *models.CohortAssignment) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	r.s.cohortAssignments[a.CohortID] = append([]models.CohortAssignment{*a}, r.s.cohortAssignments[a.CohortID]...)
	return nil
}

func (r *cohortMemoryRepo) ListCohortAssignments(_ context.Context, cohortID string) ([]models.CohortAssignment, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	items := r.s.cohortAssignments[cohortID]
	out := make([]models.CohortAssignment, len(items))
	copy(out, items)
	return out, nil
}

func (r *cohortMemoryRepo) ListCohortEvaluationsForReview(_ context.Context, cohortID string, limit int) ([]models.TeacherReviewItem, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	cohort := r.s.cohorts[cohortID]
	if cohort == nil {
		return nil, nil
	}
	members := r.s.cohortMembers[cohortID]
	var out []models.TeacherReviewItem
	for sessionID, evals := range r.s.evaluations {
		sess := r.s.sessions[sessionID]
		if sess == nil {
			continue
		}
		if _, ok := members[sess.UserID]; !ok {
			continue
		}
		stu := r.s.users[sess.UserID]
		stuName := sess.UserID
		if stu != nil {
			if stu.Name != "" {
				stuName = stu.Name
			} else {
				stuName = stu.Email
			}
		}
		for _, ev := range evals {
			if calibSkill(ev.QuestionType) == "" {
				continue
			}
			item := models.TeacherReviewItem{
				EvaluationID: ev.ID,
				SessionID:    sessionID,
				StudentID:    sess.UserID,
				StudentName:  stuName,
				QuestionID:   ev.QuestionID,
				QuestionType: ev.QuestionType,
				AnswerText:   ev.Transcript,
				AIScore:      ev.Score,
				Feedback:     ev.Feedback,
				CreatedAt:    ev.CreatedAt,
			}
			if q := r.s.questions[ev.QuestionID]; q != nil {
				var cp map[string]any
				if json.Unmarshal(q.ContentPayload, &cp) == nil {
					if p, ok := cp["prompt"].(string); ok {
						item.Prompt = p
					} else if p1, ok := cp["part1Prompt"].(string); ok {
						item.Prompt = p1
					}
				}
			}
			if note, ok := r.s.teacherEvalNotes[ev.ID][cohort.TeacherID]; ok {
				item.OverrideScore = note.OverrideScore
				item.Comment = note.Comment
			}
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *cohortMemoryRepo) GetEvaluationOwner(_ context.Context, evaluationID string) (string, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	for sessionID, evals := range r.s.evaluations {
		for _, ev := range evals {
			if ev.ID == evaluationID {
				if sess := r.s.sessions[sessionID]; sess != nil {
					return sess.UserID, nil
				}
			}
		}
	}
	return "", nil
}

func (r *cohortMemoryRepo) UpsertTeacherEvaluationNote(_ context.Context, note *models.TeacherEvaluationNote) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if note.ID == "" {
		note.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if note.CreatedAt.IsZero() {
		note.CreatedAt = now
	}
	note.UpdatedAt = now
	if r.s.teacherEvalNotes[note.EvaluationID] == nil {
		r.s.teacherEvalNotes[note.EvaluationID] = make(map[string]models.TeacherEvaluationNote)
	}
	r.s.teacherEvalNotes[note.EvaluationID][note.TeacherID] = *note
	return nil
}

func (r *cohortMemoryRepo) ListStudentCohorts(_ context.Context, studentID string) ([]models.StudentCohortView, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	var views []models.StudentCohortView
	for cohortID, members := range r.s.cohortMembers {
		if _, ok := members[studentID]; !ok {
			continue
		}
		c := r.s.cohorts[cohortID]
		if c == nil {
			continue
		}
		teacherName := c.TeacherID
		if t := r.s.users[c.TeacherID]; t != nil {
			if t.Name != "" {
				teacherName = t.Name
			} else {
				teacherName = t.Email
			}
		}
		assigns := make([]models.CohortAssignment, len(r.s.cohortAssignments[cohortID]))
		copy(assigns, r.s.cohortAssignments[cohortID])
		var feedback []models.TeacherReviewItem
		for sessionID, evals := range r.s.evaluations {
			sess := r.s.sessions[sessionID]
			if sess == nil || sess.UserID != studentID {
				continue
			}
			for _, ev := range evals {
				note, ok := r.s.teacherEvalNotes[ev.ID][c.TeacherID]
				if !ok {
					continue
				}
				feedback = append(feedback, models.TeacherReviewItem{
					EvaluationID:  ev.ID,
					SessionID:     sessionID,
					StudentID:     studentID,
					QuestionID:    ev.QuestionID,
					QuestionType:  ev.QuestionType,
					AnswerText:    ev.Transcript,
					AIScore:       ev.Score,
					Feedback:      ev.Feedback,
					OverrideScore: note.OverrideScore,
					Comment:       note.Comment,
					CreatedAt:     note.UpdatedAt,
				})
			}
		}
		views = append(views, models.StudentCohortView{
			Cohort:      *c,
			TeacherName: teacherName,
			Assignments: assigns,
			Feedback:    feedback,
		})
	}
	return views, nil
}
