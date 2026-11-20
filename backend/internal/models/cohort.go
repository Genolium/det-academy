package models

import "time"

// EmailPreferences stores notification and study reminder opt-ins for a user.
type EmailPreferences struct {
	DigestEnabled      bool `json:"digestEnabled"`
	ReminderEnabled    bool `json:"reminderEnabled"`
	StreakAlertEnabled bool `json:"streakAlertEnabled"`
	PreferredHour      int  `json:"preferredHour"`
}

// Cohort represents a teacher-managed student group (free for all educators).
type Cohort struct {
	ID          string    `json:"id"`
	TeacherID   string    `json:"teacherId"`
	Name        string    `json:"name"`
	JoinCode    string    `json:"joinCode"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"createdAt"`
}

// CohortSummary aggregates student participation and score metrics for a cohort.
type CohortSummary struct {
	Cohort
	StudentCount    int  `json:"studentCount"`
	ActiveWeekCount int  `json:"activeWeekCount"`
	AssignmentCount int  `json:"assignmentCount"`
	AverageScore    *int `json:"averageScore,omitempty"`
}

// CohortStudentProgress captures a learner's readiness and inactivity signals inside a cohort.
type CohortStudentProgress struct {
	StudentID       string    `json:"studentId"`
	Name            string    `json:"name"`
	Email           string    `json:"email"`
	JoinedAt        time.Time `json:"joinedAt"`
	LatestScore     *int      `json:"latestScore,omitempty"`
	CompletedTests  int       `json:"completedTests"`
	CurrentStreak   int       `json:"currentStreak"`
	DaysSinceActive int       `json:"daysSinceActive"`
	AtRisk          bool      `json:"atRisk"`
}

// CohortAssignment is a homework/practice milestone created by a teacher for a cohort.
type CohortAssignment struct {
	ID           string    `json:"id"`
	CohortID     string    `json:"cohortId"`
	Title        string    `json:"title"`
	TaskType     string    `json:"taskType"`
	DueDate      string    `json:"dueDate"`
	Instructions string    `json:"instructions"`
	CreatedAt    time.Time `json:"createdAt"`
}

// TeacherEvaluationNote stores an educator's rubric score override and inline feedback.
type TeacherEvaluationNote struct {
	ID            string    `json:"id"`
	EvaluationID  string    `json:"evaluationId"`
	TeacherID     string    `json:"teacherId"`
	OverrideScore *float64  `json:"overrideScore,omitempty"`
	Comment       string    `json:"comment"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// TeacherReviewItem presents a productive Speaking/Writing evaluation in a cohort workspace.
type TeacherReviewItem struct {
	EvaluationID  string    `json:"evaluationId"`
	SessionID     string    `json:"sessionId"`
	StudentID     string    `json:"studentId"`
	StudentName   string    `json:"studentName"`
	QuestionID    string    `json:"questionId"`
	QuestionType  string    `json:"questionType"`
	Prompt        string    `json:"prompt"`
	AnswerText    string    `json:"answerText"`
	AIScore       float64   `json:"aiScore"`
	Feedback      string    `json:"feedback"`
	OverrideScore *float64  `json:"overrideScore,omitempty"`
	Comment       string    `json:"comment"`
	CreatedAt     time.Time `json:"createdAt"`
}

// CohortWorkspace is the teacher detail payload for a single cohort.
type CohortWorkspace struct {
	Cohort      CohortSummary           `json:"cohort"`
	Students    []CohortStudentProgress `json:"students"`
	Assignments []CohortAssignment      `json:"assignments"`
	Reviews     []TeacherReviewItem     `json:"reviews"`
}

// StudentCohortView shows a student's joined cohort, teacher, assignments, and feedback.
type StudentCohortView struct {
	Cohort      Cohort              `json:"cohort"`
	TeacherName string              `json:"teacherName"`
	Assignments []CohortAssignment  `json:"assignments"`
	Feedback    []TeacherReviewItem `json:"feedback"`
}

// CreateCohortRequest is the payload for creating a teacher cohort.
type CreateCohortRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CreateCohortAssignmentRequest creates a cohort assignment.
type CreateCohortAssignmentRequest struct {
	Title        string `json:"title"`
	TaskType     string `json:"taskType"`
	DueDate      string `json:"dueDate"`
	Instructions string `json:"instructions"`
}

// ReviewEvaluationRequest saves a teacher score override and inline feedback comment.
type ReviewEvaluationRequest struct {
	OverrideScore *float64 `json:"overrideScore,omitempty"`
	Comment       string   `json:"comment"`
}

// JoinCohortRequest joins an authenticated student to a cohort by join code.
type JoinCohortRequest struct {
	JoinCode string `json:"joinCode"`
}
