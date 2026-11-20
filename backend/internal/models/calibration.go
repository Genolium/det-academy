package models

import "time"

type CalibrationReview struct {
	ID             string    `json:"id"`
	EvaluationID   string    `json:"evaluationId"`
	ReviewerID     string    `json:"reviewerId"`
	Skill          string    `json:"skill"` // speaking | writing
	RubricScore    int       `json:"rubricScore"`
	Notes          string    `json:"notes"`
	IsAdjudication bool      `json:"isAdjudication"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// CalibrationQueueItem represents an anonymized, consented productive-skill
// response ready for blinded human-rater review.
type CalibrationQueueItem struct {
	EvaluationID     string              `json:"evaluationId"`
	SessionID        string              `json:"sessionId"`
	QuestionID       string              `json:"questionId"`
	QuestionType     string              `json:"questionType"`
	Skill            string              `json:"skill"` // speaking | writing
	PromptText       string              `json:"promptText"`
	ResponseText     string              `json:"responseText"`
	AudioURL         string              `json:"audioUrl,omitempty"`
	ModelScore       float64             `json:"modelScore"`
	ModelRubricScore int                 `json:"modelRubricScore"`
	Provider         string              `json:"provider"`
	EvaluatorVersion string              `json:"evaluatorVersion"`
	FeedbackStatus   string              `json:"feedbackStatus"`
	CreatedAt        time.Time           `json:"createdAt"`
	Reviews          []CalibrationReview `json:"reviews"`
	ReviewCount      int                 `json:"reviewCount"`
	AdjudicatedScore *int                `json:"adjudicatedScore,omitempty"`
	MyScore          *int                `json:"myScore,omitempty"`
}

type SubmitCalibrationReviewRequest struct {
	EvaluationID   string `json:"evaluationId"`
	RubricScore    int    `json:"rubricScore"`
	Notes          string `json:"notes"`
	IsAdjudication bool   `json:"isAdjudication"`
}

type CalibrationDriftSlice struct {
	EvaluatorVersion string  `json:"evaluatorVersion"`
	Provider         string  `json:"provider"`
	Count            int     `json:"count"`
	HumanModelQWK    float64 `json:"humanModelQwk"`
	MAE              float64 `json:"mae"`
	MeanBias         float64 `json:"meanBias"` // positive = model scores higher than human
}

type CalibrationSkillMetrics struct {
	Skill            string                  `json:"skill"`
	ReviewedCount    int                     `json:"reviewedCount"`
	AdjudicatedCount int                     `json:"adjudicatedCount"`
	HumanModelQWK    float64                 `json:"humanModelQwk"`
	HumanHumanQWK    float64                 `json:"humanHumanQwk"`
	PearsonR         float64                 `json:"pearsonR"`
	MAE              float64                 `json:"mae"`
	MeanBias         float64                 `json:"meanBias"`
	DriftAlert       bool                    `json:"driftAlert"`
	DriftSlices      []CalibrationDriftSlice `json:"driftSlices"`
}

type CalibrationReportResponse struct {
	Overall           CalibrationSkillMetrics `json:"overall"`
	Speaking          CalibrationSkillMetrics `json:"speaking"`
	Writing           CalibrationSkillMetrics `json:"writing"`
	ConsentPolicyNote string                  `json:"consentPolicyNote"`
}
