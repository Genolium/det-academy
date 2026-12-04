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
	Mode                string                `json:"mode"` // ml_embedded | ml_http | baseline_cold_start | baseline_ab | baseline_fallback | baseline_requested
	ExperimentGroup     string                `json:"experimentGroup,omitempty"` // treatment_ml | control_baseline | cold_start | manual
	AlgorithmVersion    string                `json:"algorithmVersion"`
	IsColdStart         bool                  `json:"isColdStart"`
	FallbackReason      string                `json:"fallbackReason,omitempty"`
	HistoryCount        int                   `json:"historyCount"`
	ColdStartThreshold  int                   `json:"coldStartThreshold"`
	GeneratedAt         time.Time             `json:"generatedAt"`
	Items               []RecommendedExercise `json:"items"`
}

// RecommendationLog persists an issued recommendation list with its active mode,
// A/B experiment arm, model version, and summarized feature snapshot.
type RecommendationLog struct {
	ID               string                `json:"id"`
	UserID           string                `json:"userId"`
	Mode             string                `json:"mode"`
	ExperimentGroup  string                `json:"experimentGroup,omitempty"`
	AlgorithmVersion string                `json:"algorithmVersion"`
	FallbackReason   string                `json:"fallbackReason,omitempty"`
	FeaturesSummary  map[string]float64    `json:"featuresSummary,omitempty"`
	RecommendedItems []RecommendedExercise `json:"recommendedItems"`
	CreatedAt        time.Time             `json:"createdAt"`
}

// RecommendationClickRequest records that a learner clicked a recommended exercise.
type RecommendationClickRequest struct {
	RecommendationLogID string `json:"recommendationLogId"`
	QuestionID          string `json:"questionId"`
	Rank                int    `json:"rank"`
}

// RecommendationOutcomeRequest records whether the learner completed and succeeded
// on a previously recommended exercise.
type RecommendationOutcomeRequest struct {
	RecommendationLogID string  `json:"recommendationLogId"`
	QuestionID          string  `json:"questionId"`
	IsCorrect           bool    `json:"isCorrect"`
	Score               float64 `json:"score"`
}

// RecommenderABGroupMetrics summarizes impressions, clicks, completions, retention, and theta delta for one A/B arm.
type RecommenderABGroupMetrics struct {
	Group              string  `json:"group"`
	Users              int     `json:"users"`
	Impressions        int     `json:"impressions"`
	Clicks             int     `json:"clicks"`
	CTR                float64 `json:"ctr"`
	Completions        int     `json:"completions"`
	CompletionRate     float64 `json:"completionRate"`
	OutcomeSuccessRate float64 `json:"outcomeSuccessRate"`
	MeanOutcomeScore   float64 `json:"meanOutcomeScore"`
	RetentionD7Rate    float64 `json:"retentionD7Rate"`
	MeanThetaDelta     float64 `json:"meanThetaDelta"`
}

// RecommenderABSummary compares control_baseline vs treatment_ml in GET /api/v1/admin/analytics/recommender-ab.
type RecommenderABSummary struct {
	WindowDays           int                       `json:"windowDays"`
	ABEnabled            bool                      `json:"abEnabled"`
	SaltVersion          string                    `json:"saltVersion"`
	Control              RecommenderABGroupMetrics `json:"control"`
	Treatment            RecommenderABGroupMetrics `json:"treatment"`
	CTRLift              float64                   `json:"ctrLift"`
	CTRPValue            float64                   `json:"ctrPValue"`
	CompletionLift       float64                   `json:"completionLift"`
	CompletionPValue     float64                   `json:"completionPValue"`
	RecommendedMDE       float64                   `json:"recommendedMde"`
	RequiredSamplePerArm int                       `json:"requiredSamplePerArm"`
	GeneratedAt          time.Time                 `json:"generatedAt"`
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

// ErrorTutorRequest configures a grounded AI breakdown over the learner's Error Notebook.
type ErrorTutorRequest struct {
	FocusSkill   string `json:"focusSkill,omitempty"`
	FocusErrorID string `json:"focusErrorId,omitempty"`
}

// ErrorTutorCitation references one verified DET rubric/grammar chunk used in grounding.
type ErrorTutorCitation struct {
	ChunkID string `json:"chunkId"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
}

// ErrorTutorDrillStep is one concrete micro-practice step generated by the tutor.
type ErrorTutorDrillStep struct {
	Step   int    `json:"step"`
	Skill  string `json:"skill"`
	Title  string `json:"title"`
	Action string `json:"action"`
}

// ErrorTutorResponse returns a diagnosis, 3-step drill plan, and verifiable rubric citations.
type ErrorTutorResponse struct {
	Diagnosis           string                `json:"diagnosis"`
	FocusSkill          string                `json:"focusSkill"`
	DrillPlan           []ErrorTutorDrillStep `json:"drillPlan"`
	Citations           []ErrorTutorCitation  `json:"citations"`
	GroundingConfidence float64               `json:"groundingConfidence"`
	Mode                string                `json:"mode"` // llm_grounded | deterministic_rag_fallback
	AnalyzedErrorsCount int                   `json:"analyzedErrorsCount"`
	GeneratedAt         time.Time             `json:"generatedAt"`
}
