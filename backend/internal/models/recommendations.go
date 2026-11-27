package models

import "time"

// RecommendedExercise represents one ranked exercise returned to the learner.
// It never includes correct_answers so the answer key stays server-side.
type RecommendedExercise struct {
	Rank             int      `json:"rank"`
	QuestionID       string   `json:"questionId"`
	QuestionType     string   `json:"questionType"`
	Skill            string   `json:"skill"`
	DifficultyBand   string   `json:"difficultyBand"`
	Title            string   `json:"title"`
	EstimatedMinutes int      `json:"estimatedMinutes"`
	Score            float64  `json:"score"`
	Reason           string   `json:"reason"`
	TopSignals       []string `json:"topSignals,omitempty"`
	ActionURL        string   `json:"actionUrl"`
}

// RecommendationResponse is returned by GET /api/v1/user/recommendations.
type RecommendationResponse struct {
	RecommendationLogID string                `json:"recommendationLogId"`
	Mode                string                `json:"mode"` // ml_embedded | ml_http | baseline_cold_start | baseline_fallback | baseline_requested
	AlgorithmVersion    string                `json:"algorithmVersion"`
	IsColdStart         bool                  `json:"isColdStart"`
	FallbackReason      string                `json:"fallbackReason,omitempty"`
	HistoryCount        int                   `json:"historyCount"`
	ColdStartThreshold  int                   `json:"coldStartThreshold"`
	GeneratedAt         time.Time             `json:"generatedAt"`
	Items               []RecommendedExercise `json:"items"`
}

// RecommendationLog persists an issued recommendation list with its active mode,
// model version, and summarized feature snapshot for audit and offline evaluation.
type RecommendationLog struct {
	ID               string                `json:"id"`
	UserID           string                `json:"userId"`
	Mode             string                `json:"mode"`
	AlgorithmVersion string                `json:"algorithmVersion"`
	FallbackReason   string                `json:"fallbackReason,omitempty"`
	FeaturesSummary  map[string]float64    `json:"featuresSummary,omitempty"`
	RecommendedItems []RecommendedExercise `json:"recommendedItems"`
	CreatedAt        time.Time             `json:"createdAt"`
}

// RecommendationOutcomeRequest records whether the learner completed and succeeded
// on a previously recommended exercise.
type RecommendationOutcomeRequest struct {
	RecommendationLogID string  `json:"recommendationLogId"`
	QuestionID          string  `json:"questionId"`
	IsCorrect           bool    `json:"isCorrect"`
	Score               float64 `json:"score"`
}

// WeeklyPlanDay describes one forward-looking day in the 7-day study schedule.
type WeeklyPlanDay struct {
	Date           string      `json:"date"`    // YYYY-MM-DD in user's timezone
	Weekday        string      `json:"weekday"` // mon..sun
	BudgetMinutes  int         `json:"budgetMinutes"`
	PlannedMinutes int         `json:"plannedMinutes"`
	IsRestDay      bool        `json:"isRestDay"`
	FocusSkill     string      `json:"focusSkill"`
	DueErrorsCount int         `json:"dueErrorsCount"`
	DueSRSCount    int         `json:"dueSrsCount"`
	Tasks          []DailyTask `json:"tasks"`
}

// WeeklyPlanResponse is returned by GET /api/v1/user/plan/weekly.
type WeeklyPlanResponse struct {
	Configured         bool            `json:"configured"`
	StartDate          string          `json:"startDate"`
	EndDate            string          `json:"endDate"`
	Timezone           string          `json:"timezone"`
	TargetScore        int             `json:"targetScore"`
	TargetDate         string          `json:"targetDate"`
	WeeklyBudgetMinutes int            `json:"weeklyBudgetMinutes"`
	TotalPlannedMinutes int            `json:"totalPlannedMinutes"`
	WeakestSkill       string          `json:"weakestSkill"`
	Days               []WeeklyPlanDay `json:"days"`
}
