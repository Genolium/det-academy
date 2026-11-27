package recommender

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"det-academy-backend/internal/models"
)

// FeatureCount is the fixed length of the shared Python/Go feature vector.
const FeatureCount = 12

// FeatureNames MUST stay in identical order to ml/features.py FEATURE_NAMES.
var FeatureNames = [FeatureCount]string{
	"skill_gap_norm",
	"skill_not_measured",
	"user_skill_mastery",
	"type_error_rate",
	"due_error_match",
	"difficulty_match",
	"days_since_seen_norm",
	"recent_fail_streak",
	"time_budget_fit",
	"exam_urgency",
	"irt_fisher_info",
	"skill_share_7d",
}

// FeatureVector holds the 12 normalized candidate features in canonical order.
type FeatureVector [FeatureCount]float64

// UserContext aggregates a learner's signals once per ranking call.
type UserContext struct {
	TargetScore         int
	DailyMinutes        int
	DaysUntilExam       int
	HistoryCount        int
	UserTheta           float64
	SkillScores         map[string]int
	SkillMeasured       map[string]bool
	SkillMastery        map[string]float64
	TypeAttempts        map[string]int
	TypeErrors          map[string]int
	TypeFailStreak      map[string]int
	DueErrorQuestionIDs map[string]bool
	DueErrorTypes       map[string]int
	LastSeenByQuestion  map[string]time.Time
	LastSeenByType      map[string]time.Time
	SkillShare7d        map[string]float64
}

// SkillForType maps a DET question type to one of the four core skills.
func SkillForType(qType string) string {
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "READ_SELECT", "FILL_BLANKS", "C_TEST", "INTERACTIVE_READING":
		return "reading"
	case "LISTEN_TYPE", "INTERACTIVE_LISTENING":
		return "listening"
	case "WRITE_PHOTO", "INTERACTIVE_WRITING", "WRITING_SAMPLE":
		return "writing"
	case "SPEAK_PHOTO", "READ_THEN_SPEAK", "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE", "READ_ALOUD":
		return "speaking"
	default:
		return "reading"
	}
}

// SkillLabelRU returns the Russian display label for a skill key.
func SkillLabelRU(skill string) string {
	switch skill {
	case "reading":
		return "Reading"
	case "listening":
		return "Listening"
	case "writing":
		return "Writing"
	case "speaking":
		return "Speaking"
	default:
		return "Reading"
	}
}

// DrillSlugForType returns the frontend drill route slug for a question type.
func DrillSlugForType(qType string) string {
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "READ_SELECT":
		return "read-and-select"
	case "FILL_BLANKS":
		return "fill-in-the-blanks"
	case "C_TEST", "INTERACTIVE_READING":
		return "read-and-complete"
	case "LISTEN_TYPE", "INTERACTIVE_LISTENING":
		return "listen-and-type"
	case "SPEAK_PHOTO", "READ_THEN_SPEAK":
		return "speak-about-photo"
	case "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE", "READ_ALOUD":
		return "speaking-sample"
	case "WRITE_PHOTO":
		return "write-about-the-photo"
	case "WRITING_SAMPLE", "INTERACTIVE_WRITING":
		return "writing-inspector"
	default:
		return "read-and-select"
	}
}

// TitleForType returns a clear human-readable title for a DET exercise type.
func TitleForType(qType string) string {
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "READ_SELECT":
		return "Read and Select"
	case "FILL_BLANKS":
		return "Fill in the Blanks"
	case "C_TEST":
		return "Read and Complete"
	case "LISTEN_TYPE":
		return "Listen and Type"
	case "INTERACTIVE_READING":
		return "Interactive Reading"
	case "INTERACTIVE_LISTENING":
		return "Interactive Listening"
	case "SPEAK_PHOTO":
		return "Speak About the Photo"
	case "READ_THEN_SPEAK":
		return "Read, Then Speak"
	case "INTERACTIVE_SPEAKING":
		return "Interactive Speaking"
	case "SPEAKING_SAMPLE":
		return "Speaking Sample"
	case "WRITE_PHOTO":
		return "Write About the Photo"
	case "INTERACTIVE_WRITING":
		return "Interactive Writing"
	case "WRITING_SAMPLE":
		return "Writing Sample"
	default:
		return qType
	}
}

// EstimatedMinutesForType estimates learner effort in minutes for one exercise.
func EstimatedMinutesForType(qType string, timeLimitSec int) int {
	if timeLimitSec > 0 {
		mins := int(math.Ceil(float64(timeLimitSec) / 60.0))
		if mins < 1 {
			mins = 1
		}
		if mins > 10 {
			mins = 10
		}
		return mins
	}
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "READ_SELECT", "FILL_BLANKS":
		return 2
	case "LISTEN_TYPE", "WRITE_PHOTO", "SPEAK_PHOTO", "READ_THEN_SPEAK":
		return 3
	case "C_TEST", "SPEAKING_SAMPLE":
		return 4
	case "INTERACTIVE_LISTENING", "INTERACTIVE_SPEAKING", "WRITING_SAMPLE":
		return 5
	case "INTERACTIVE_READING", "INTERACTIVE_WRITING":
		return 7
	default:
		return 3
	}
}

// DifficultyBandToB maps a CEFR band to an IRT difficulty parameter b in [-2, 2].
func DifficultyBandToB(band string) float64 {
	switch strings.ToUpper(strings.TrimSpace(band)) {
	case "A2":
		return -1.2
	case "B1":
		return -0.4
	case "B2":
		return 0.4
	case "C1":
		return 1.2
	case "C2":
		return 1.8
	default:
		return 0.0
	}
}

// ScoreToTheta converts a DET score (10..160) to latent ability theta in [-3, 3].
func ScoreToTheta(score int) float64 {
	if score <= 10 {
		return -3.0
	}
	if score >= 160 {
		return 3.0
	}
	return -3.0 + 6.0*(float64(score-10)/150.0)
}

// FisherInformation2PL computes 2PL IRT Fisher information with D=1.7.
func FisherInformation2PL(theta, b, a float64) float64 {
	if a <= 0 {
		a = 1.0
	}
	const d = 1.7
	z := d * a * (theta - b)
	var p float64
	switch {
	case z >= 20:
		p = 1.0
	case z <= -20:
		p = 0.0
	default:
		p = 1.0 / (1.0 + math.Exp(-z))
	}
	return d * d * a * a * p * (1.0 - p)
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0.0
	}
	if v < 0.0 {
		return 0.0
	}
	if v > 1.0 {
		return 1.0
	}
	return v
}

// ExtractUserContext computes aggregate user features from persisted tables.
func ExtractUserContext(
	goal *models.UserGoal,
	sessions []models.TestSession,
	errors []models.UserErrorItem,
	mastery map[string]models.UserSkillMastery,
	attempts []models.PracticeAttempt,
	now time.Time,
) *UserContext {
	ctx := &UserContext{
		TargetScore:         120,
		DailyMinutes:        30,
		DaysUntilExam:       30,
		SkillScores:         map[string]int{},
		SkillMeasured:       map[string]bool{},
		SkillMastery:        map[string]float64{},
		TypeAttempts:        map[string]int{},
		TypeErrors:          map[string]int{},
		TypeFailStreak:      map[string]int{},
		DueErrorQuestionIDs: map[string]bool{},
		DueErrorTypes:       map[string]int{},
		LastSeenByQuestion:  map[string]time.Time{},
		LastSeenByType:      map[string]time.Time{},
		SkillShare7d:        map[string]float64{},
	}

	if goal != nil {
		if goal.TargetScore >= 10 && goal.TargetScore <= 160 {
			ctx.TargetScore = goal.TargetScore
		}
		if goal.DailyMinutes > 0 {
			ctx.DailyMinutes = goal.DailyMinutes
		}
		if goal.TargetDate != "" {
			if targetDay, err := time.Parse("2006-01-02", goal.TargetDate); err == nil {
				days := int(math.Ceil(targetDay.Sub(now.UTC()).Hours() / 24.0))
				if days < 1 {
					days = 1
				}
				ctx.DaysUntilExam = days
			}
		}
	}

	for skill, m := range mastery {
		ctx.SkillMastery[strings.ToLower(skill)] = clamp01(m.MasteryScore)
	}

	// Sort sessions newest-first to pick latest measured modality scores and theta.
	completed := make([]models.TestSession, 0, len(sessions))
	for _, s := range sessions {
		if s.Status == "COMPLETED" {
			completed = append(completed, s)
		}
	}
	sort.Slice(completed, func(i, j int) bool {
		ti := completed[i].CreatedAt
		if completed[i].CompletedAt != nil {
			ti = *completed[i].CompletedAt
		}
		tj := completed[j].CreatedAt
		if completed[j].CompletedAt != nil {
			tj = *completed[j].CompletedAt
		}
		return ti.After(tj)
	})

	thetaSet := false
	for _, s := range completed {
		if !thetaSet {
			if s.Theta != 0 {
				ctx.UserTheta = s.Theta
				thetaSet = true
			} else if s.OverallScore != nil && *s.OverallScore > 0 {
				ctx.UserTheta = ScoreToTheta(*s.OverallScore)
				thetaSet = true
			}
		}
		if !ctx.SkillMeasured["reading"] && s.ReadingScore != nil && *s.ReadingScore > 0 {
			ctx.SkillScores["reading"] = *s.ReadingScore
			ctx.SkillMeasured["reading"] = true
		}
		if !ctx.SkillMeasured["listening"] && s.ListeningScore != nil && *s.ListeningScore > 0 {
			ctx.SkillScores["listening"] = *s.ListeningScore
			ctx.SkillMeasured["listening"] = true
		}
		if !ctx.SkillMeasured["writing"] && s.WritingScore != nil && *s.WritingScore > 0 {
			ctx.SkillScores["writing"] = *s.WritingScore
			ctx.SkillMeasured["writing"] = true
		}
		if !ctx.SkillMeasured["speaking"] && s.SpeakingScore != nil && *s.SpeakingScore > 0 {
			ctx.SkillScores["speaking"] = *s.SpeakingScore
			ctx.SkillMeasured["speaking"] = true
		}
	}

	// Process error notebook items for due SM-2 reviews and per-type error density.
	for _, item := range errors {
		if item.Mastered {
			continue
		}
		isDue := item.NextReviewAt == nil || !item.NextReviewAt.After(now)
		if isDue {
			if item.QuestionID != "" {
				ctx.DueErrorQuestionIDs[item.QuestionID] = true
			}
			ctx.DueErrorTypes[item.QuestionType]++
		}
	}

	// Sort attempts newest-first so we can compute recent fail streaks & last-seen timestamps.
	sortedAttempts := make([]models.PracticeAttempt, len(attempts))
	copy(sortedAttempts, attempts)
	sort.Slice(sortedAttempts, func(i, j int) bool {
		return sortedAttempts[i].CreatedAt.After(sortedAttempts[j].CreatedAt)
	})

	cutoff7d := now.AddDate(0, 0, -7)
	skillCounts7d := map[string]int{}
	total7d := 0
	streakBroken := map[string]bool{}

	for _, a := range sortedAttempts {
		qType := a.QuestionType
		ctx.TypeAttempts[qType]++
		if !a.IsCorrect {
			ctx.TypeErrors[qType]++
		}
		if !streakBroken[qType] {
			if !a.IsCorrect {
				ctx.TypeFailStreak[qType]++
			} else {
				streakBroken[qType] = true
			}
		}
		if a.QuestionID != "" {
			if _, exists := ctx.LastSeenByQuestion[a.QuestionID]; !exists {
				ctx.LastSeenByQuestion[a.QuestionID] = a.CreatedAt
			}
		}
		if _, exists := ctx.LastSeenByType[qType]; !exists {
			ctx.LastSeenByType[qType] = a.CreatedAt
		}
		if !a.CreatedAt.Before(cutoff7d) {
			skill := SkillForType(qType)
			skillCounts7d[skill]++
			total7d++
		}
	}

	if total7d > 0 {
		for skill, count := range skillCounts7d {
			ctx.SkillShare7d[skill] = float64(count) / float64(total7d)
		}
	}

	if !thetaSet {
		// Derive approximate theta from average mastery when no mock session exists yet.
		if len(ctx.SkillMastery) > 0 {
			sum := 0.0
			for _, m := range ctx.SkillMastery {
				sum += m
			}
			avg := sum / float64(len(ctx.SkillMastery))
			ctx.UserTheta = -2.0 + 4.0*avg
		}
	}

	// Cold-start history count combines practice attempts, completed mocks/diagnostics, and logged errors.
	ctx.HistoryCount = len(attempts) + len(completed)*5 + len(errors)
	return ctx
}

// ExtractFeatures computes the 12 canonical features for a single candidate question.
func ExtractFeatures(u *UserContext, q models.Question, now time.Time) FeatureVector {
	skill := SkillForType(q.Type)

	// 0: skill_gap_norm, 1: skill_not_measured
	skillGapNorm := 0.55
	skillNotMeasured := 1.0
	if u.SkillMeasured[skill] {
		skillNotMeasured = 0.0
		gap := float64(u.TargetScore - u.SkillScores[skill])
		if gap < 0 {
			gap = 0
		}
		skillGapNorm = clamp01(gap / 60.0)
	}

	// 2: user_skill_mastery
	masteryVal := 0.5
	if m, ok := u.SkillMastery[skill]; ok {
		masteryVal = clamp01(m)
	} else if u.SkillMeasured[skill] {
		masteryVal = clamp01(float64(u.SkillScores[skill]-10) / 150.0)
	}

	// 3: type_error_rate (Laplace-smoothed prior)
	attempts := u.TypeAttempts[q.Type]
	typeErrs := u.TypeErrors[q.Type]
	dueTypeCount := u.DueErrorTypes[q.Type]
	typeErrorRate := 0.35
	if attempts > 0 || dueTypeCount > 0 {
		typeErrorRate = clamp01(float64(typeErrs+dueTypeCount) / float64(attempts+dueTypeCount+2))
	}

	// 4: due_error_match
	dueErrorMatch := 0.0
	if u.DueErrorQuestionIDs[q.ID] {
		dueErrorMatch = 1.0
	} else if dueTypeCount > 0 {
		dueErrorMatch = 0.75
	}

	// 5: difficulty_match (Zone of Proximal Development: optimal b ≈ theta + 0.25)
	b := DifficultyBandToB(q.DifficultyBand)
	if q.IrtB != nil {
		b = *q.IrtB
	}
	a := 1.0
	if q.IrtA != nil && *q.IrtA > 0 {
		a = *q.IrtA
	}
	targetB := u.UserTheta + 0.25
	difficultyMatch := clamp01(math.Exp(-0.5 * math.Pow(b-targetB, 2)))

	// 6: days_since_seen_norm
	daysSinceSeenNorm := 1.0
	if lastSeen, ok := u.LastSeenByQuestion[q.ID]; ok {
		days := now.Sub(lastSeen).Hours() / 24.0
		daysSinceSeenNorm = clamp01(days / 14.0)
	} else if lastTypeSeen, ok := u.LastSeenByType[q.Type]; ok {
		days := now.Sub(lastTypeSeen).Hours() / 24.0
		daysSinceSeenNorm = clamp01((days + 3.0) / 14.0)
	}

	// 7: recent_fail_streak
	failStreakNorm := clamp01(float64(u.TypeFailStreak[q.Type]) / 4.0)

	// 8: time_budget_fit
	estMin := EstimatedMinutesForType(q.Type, q.TimeLimitSec)
	budget := u.DailyMinutes
	if budget <= 0 {
		budget = 30
	}
	timeBudgetFit := 1.0
	if estMin > budget {
		timeBudgetFit = clamp01(float64(budget) / float64(estMin))
	} else if float64(estMin) > float64(budget)*0.5 {
		timeBudgetFit = 0.85
	}

	// 9: exam_urgency
	examUrgency := clamp01(1.0 / math.Sqrt(math.Max(1.0, float64(u.DaysUntilExam))/7.0))

	// 10: irt_fisher_info (normalized to [0, 1])
	fisher := FisherInformation2PL(u.UserTheta, b, a)
	irtFisherNorm := clamp01(fisher / 1.5)

	// 11: skill_share_7d
	skillShare7d := clamp01(u.SkillShare7d[skill])

	return FeatureVector{
		skillGapNorm,
		skillNotMeasured,
		masteryVal,
		typeErrorRate,
		dueErrorMatch,
		difficultyMatch,
		daysSinceSeenNorm,
		failStreakNorm,
		timeBudgetFit,
		examUrgency,
		irtFisherNorm,
		skillShare7d,
	}
}

// ExplainCandidate builds a concise Russian reason and top signal tags for UI display.
func ExplainCandidate(fv FeatureVector, skill string) (string, []string) {
	type signal struct {
		weight float64
		tag    string
		reason string
	}
	skillName := SkillLabelRU(skill)
	candidates := []signal{
		{
			weight: fv[4] * 1.25,
			tag:    "Интервальный повтор ошибки",
			reason: fmt.Sprintf("Подошла дата интервального повторения ошибки по навыку %s", skillName),
		},
		{
			weight: fv[1] * 0.95,
			tag:    "Неизмеренный навык",
			reason: fmt.Sprintf("Навык %s ещё не измерен в полной диагностике — рекомендуется проверить", skillName),
		},
		{
			weight: fv[0] * 1.05,
			tag:    "Отставание от цели",
			reason: fmt.Sprintf("Навык %s сильнее всего отстаёт от целевого балла", skillName),
		},
		{
			weight: (1.0 - fv[2]) * 0.85,
			tag:    "Низкое освоение",
			reason: fmt.Sprintf("Низкий текущий уровень освоения навыка %s — нужен прицельный дрилл", skillName),
		},
		{
			weight: fv[7] * 0.90,
			tag:    "Серия ошибок",
			reason: fmt.Sprintf("Недавняя серия ошибок в этом типе заданий (%s) требует закрепления", skillName),
		},
		{
			weight: fv[5] * 0.72,
			tag:    "Оптимальная сложность (IRT)",
			reason: fmt.Sprintf("Сложность задания точно соответствует вашему текущему уровню (%s)", skillName),
		},
		{
			weight: fv[10] * 0.65,
			tag:    "Высокая информативность",
			reason: fmt.Sprintf("Задание даёт максимальный прирост точности оценки навыка %s", skillName),
		},
		{
			weight: fv[6] * 0.50,
			tag:    "Давно не повторялось",
			reason: fmt.Sprintf("Этот формат заданий по навыку %s давно не встречался в практике", skillName),
		},
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].weight > candidates[j].weight
	})

	topTags := make([]string, 0, 3)
	for _, c := range candidates {
		if c.weight >= 0.35 && len(topTags) < 3 {
			topTags = append(topTags, c.tag)
		}
	}
	if len(topTags) == 0 {
		topTags = append(topTags, "Сбалансированная практика")
	}

	reason := candidates[0].reason
	if candidates[0].weight < 0.35 {
		reason = fmt.Sprintf("Поддерживающая тренировка навыка %s в рамках дневного бюджета времени", skillName)
	}
	return reason, topTags
}

// SummarizeFeatures averages feature values across ranked items for audit logging.
func SummarizeFeatures(vectors []FeatureVector) map[string]float64 {
	summary := make(map[string]float64, FeatureCount)
	if len(vectors) == 0 {
		return summary
	}
	for i := 0; i < FeatureCount; i++ {
		sum := 0.0
		for _, v := range vectors {
			sum += v[i]
		}
		summary[FeatureNames[i]] = math.Round((sum/float64(len(vectors)))*10000) / 10000
	}
	return summary
}
