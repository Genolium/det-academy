package service

import (
	"context"
	"crypto/rand"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type StudyService struct {
	storage       repository.Storage
	theoryService *TheoryService
	catService    *CATService
	aiClient      ErrorTutorAIClient
}

func NewStudyService(storage repository.Storage, theoryService *TheoryService, catService *CATService) *StudyService {
	return &StudyService{
		storage:       storage,
		theoryService: theoryService,
		catService:    catService,
	}
}

func emitLearningEvent(ctx context.Context, repo repository.StudyRepository, userID, eventType, key string, payload any) {
	if repo == nil || userID == "" || key == "" {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) == 0 {
		raw = []byte(`{}`)
	}
	_, _ = repo.RecordLearningEvent(ctx, &models.LearningEvent{
		ID:             uuid.NewString(),
		UserID:         userID,
		EventType:      eventType,
		Payload:        raw,
		IdempotencyKey: key,
		CreatedAt:      time.Now().UTC(),
	})
}

func intVal(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func timeVal(p *time.Time) time.Time {
	if p == nil {
		return time.Time{}
	}
	return *p
}

// --- Goals & Personalized Study Plan ---

// ErrGoalsNotConfigured means the student has not chosen a target yet. The
// service never invents a target score, a deadline or a university for them.
var ErrGoalsNotConfigured = errors.New("study goals are not configured")

func (s *StudyService) GetGoals(ctx context.Context, userID string) (*models.UserGoal, error) {
	goal, err := s.storage.Study().GetGoals(ctx, userID)
	if err != nil {
		return nil, err
	}
	if goal == nil {
		return nil, ErrGoalsNotConfigured
	}
	return goal, nil
}

func (s *StudyService) UpdateGoals(ctx context.Context, userID string, req models.UpdateGoalsRequest) (*models.UserGoal, error) {
	if req.TargetScore < 10 || req.TargetScore > 160 || req.TargetScore%5 != 0 {
		return nil, errors.New("targetScore must be between 10 and 160 in steps of 5")
	}
	if req.DailyMinutes < 15 || req.DailyMinutes > 240 {
		return nil, errors.New("dailyMinutes must be between 15 and 240")
	}
	if req.TargetDate == "" {
		return nil, errors.New("targetDate is required")
	}
	if _, err := time.Parse("2006-01-02", req.TargetDate); err != nil {
		return nil, errors.New("targetDate must use the YYYY-MM-DD format")
	}

	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "UTC"
	} else if _, locErr := time.LoadLocation(tz); locErr != nil {
		return nil, errors.New("timezone must be a valid IANA timezone identifier")
	}

	var schedule map[string]int
	if len(req.WeekdayMinutes) > 0 {
		validDays := map[string]bool{"mon": true, "tue": true, "wed": true, "thu": true, "fri": true, "sat": true, "sun": true}
		schedule = make(map[string]int, len(req.WeekdayMinutes))
		for rawDay, mins := range req.WeekdayMinutes {
			day := strings.ToLower(strings.TrimSpace(rawDay))
			if !validDays[day] {
				return nil, fmt.Errorf("invalid weekday key %q", rawDay)
			}
			if mins < 0 || mins > 240 {
				return nil, fmt.Errorf("weekdayMinutes[%s] must be between 0 and 240", day)
			}
			schedule[day] = mins
		}
	}

	goal := &models.UserGoal{
		UserID:             userID,
		TargetScore:        req.TargetScore,
		TargetDate:         req.TargetDate,
		DailyMinutes:       req.DailyMinutes,
		TargetUniversityID: req.TargetUniversityID,
		Timezone:           tz,
		WeekdayMinutes:     schedule,
		UpdatedAt:          time.Now().UTC(),
	}

	if err := s.storage.Study().UpsertGoals(ctx, goal); err != nil {
		return nil, fmt.Errorf("failed to save user goals: %w", err)
	}

	return goal, nil
}

// GetDashboard returns the single authenticated payload consumed by the
// dashboard. It keeps the per-resource endpoints for mutations and fallback.
func (s *StudyService) GetDashboard(ctx context.Context, userID string, utcOffsetMinutes int) (*models.DashboardResponse, error) {
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	streak, err := s.GetStreak(ctx, userID, utcOffsetMinutes)
	if err != nil {
		return nil, err
	}
	theory, err := s.theoryService.GetProgress(ctx, userID)
	if err != nil {
		return nil, err
	}
	rawSessions, err := s.catService.GetUserSessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	sessions := make([]models.TestSession, 0, len(rawSessions))
	for _, session := range rawSessions {
		if session.Status != "COMPLETED" || intVal(session.OverallScore) <= 0 {
			continue
		}
		// The dashboard only needs scores and timestamps. Never ship the
		// per-session content snapshot to the browser.
		session.ContentSnapshot = nil
		sessions = append(sessions, session)
	}

	bestWpm, err := s.storage.Study().GetBestTypingWPM(ctx, userID)
	if err != nil {
		return nil, err
	}
	errorsList, err := s.GetErrors(ctx, userID)
	if err != nil {
		return nil, err
	}
	if errorsList == nil {
		errorsList = []models.UserErrorItem{}
	}

	plan, planErr := s.buildStudyPlanWithData(ctx, userID, rawSessions, theory.CompletedLessons, errorsList)
	goalsConfigured := true
	if errors.Is(planErr, ErrGoalsNotConfigured) {
		goalsConfigured = false
		plan = nil
	} else if planErr != nil {
		return nil, planErr
	}

	return &models.DashboardResponse{
		Streak:          *streak,
		Theory:          *theory,
		Sessions:        sessions,
		StudyPlan:       plan,
		GoalsConfigured: goalsConfigured,
		BestWpm:         bestWpm,
		Errors:          errorsList,
	}, nil
}

func (s *StudyService) GetStudyPlan(ctx context.Context, userID string) (*models.StudyPlanResponse, error) {
	return s.buildStudyPlanWithData(ctx, userID, nil, nil, nil)
}

func (s *StudyService) buildStudyPlanWithData(
	ctx context.Context,
	userID string,
	preloadedSessions []models.TestSession,
	preloadedTheory []string,
	preloadedErrors []models.UserErrorItem,
) (*models.StudyPlanResponse, error) {
	goal, err := s.GetGoals(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Calculate days remaining
	targetTime, parseErr := time.Parse("2006-01-02", goal.TargetDate)
	if parseErr != nil {
		targetTime = time.Now().UTC().AddDate(0, 1, 0)
	}
	daysRemaining := int(math.Ceil(time.Until(targetTime).Hours() / 24))
	if daysRemaining < 1 {
		daysRemaining = 1
	}

	// Get user test sessions (reuse preloaded slice from GetDashboard when provided)
	sessions := preloadedSessions
	if sessions == nil {
		sessions, _ = s.catService.GetUserSessions(ctx, userID)
	}
	var completedSessions []models.TestSession
	for _, sess := range sessions {
		if sess.Status == "COMPLETED" && intVal(sess.OverallScore) > 0 {
			completedSessions = append(completedSessions, sess)
		}
	}

	// Sort sessions by completedAt descending
	sort.Slice(completedSessions, func(i, j int) bool {
		return timeVal(completedSessions[i].CompletedAt).After(timeVal(completedSessions[j].CompletedAt))
	})

	currentEstimate := 0
	weakestSkill := "Не определено (требуется диагностический тест)"
	lowestScore := 161

	if len(completedSessions) > 0 {
		latest := completedSessions[0]
		// Use the latest confirmed attempt, not the best historical score.
		currentEstimate = intVal(latest.OverallScore)

		// Analyze lowest modality
		modalities := []struct {
			name  string
			score int
		}{
			{"Speaking (Устная речь)", intVal(latest.SpeakingScore)},
			{"Writing (Письменная речь)", intVal(latest.WritingScore)},
			{"Reading (Чтение)", intVal(latest.ReadingScore)},
			{"Listening (Аудирование)", intVal(latest.ListeningScore)},
		}

		for _, m := range modalities {
			if m.score > 0 && m.score < lowestScore {
				lowestScore = m.score
				weakestSkill = m.name
			}
		}
	}

	// Theory progress against the trackable DET task lessons.
	allLessonSlugs := LessonSlugs
	theoryProgress := preloadedTheory
	if theoryProgress == nil {
		theoryProgress, _ = s.storage.Theory().GetUserProgress(ctx, userID)
	}
	validLessons := map[string]bool{}
	for _, slug := range allLessonSlugs {
		validLessons[slug] = true
	}
	completedValid := 0
	for _, slug := range theoryProgress {
		if validLessons[slug] {
			completedValid++
		}
	}
	theoryPct := float64(completedValid) / float64(len(allLessonSlugs))
	if theoryPct > 1.0 {
		theoryPct = 1.0
	}

	mockRatio := 0.0
	if currentEstimate > 0 {
		mockRatio = math.Min(1.0, float64(currentEstimate)/float64(goal.TargetScore))
	}
	// A single attempt is not evidence. Readiness is only reported once there
	// are at least two completed mock tests.
	readinessAvailable := len(completedSessions) >= 2
	readinessPercent := 0
	readinessBasis := fmt.Sprintf(
		"Недостаточно данных: нужен минимум 2 завершённых mock-теста (сейчас %d).",
		len(completedSessions),
	)
	if readinessAvailable {
		// Evaluate 4 modalities completeness and consistency across recent mock sessions
		recentSessions := completedSessions
		if len(recentSessions) > 3 {
			recentSessions = recentSessions[:3]
		}

		// 1. Modality completeness: do all 4 skills have measured scores in the latest session?
		latest := recentSessions[0]
		measuredCount := 0
		if intVal(latest.ReadingScore) > 0 {
			measuredCount++
		}
		if intVal(latest.ListeningScore) > 0 {
			measuredCount++
		}
		if intVal(latest.WritingScore) > 0 {
			measuredCount++
		}
		if intVal(latest.SpeakingScore) > 0 {
			measuredCount++
		}
		completenessRatio := float64(measuredCount) / 4.0

		// 2. Stability score: measure spread across up to 3 recent completed sessions
		stabilityFactor := 1.0
		if len(recentSessions) >= 2 {
			limit := len(recentSessions)
			if limit > 3 {
				limit = 3
			}
			minScore := intVal(recentSessions[0].OverallScore)
			maxScore := minScore
			for i := 1; i < limit; i++ {
				sc := intVal(recentSessions[i].OverallScore)
				if sc < minScore {
					minScore = sc
				}
				if sc > maxScore {
					maxScore = sc
				}
			}
			diff := float64(maxScore - minScore)
			// If variance across recent attempts is very large (> 25 pts), reduce readiness confidence
			if diff > 25 {
				stabilityFactor = 0.85
			} else if diff <= 10 {
				stabilityFactor = 1.0
			} else {
				stabilityFactor = 0.95
			}
		}

		// Combined formula: 30% theory + 50% target ratio + 20% modality completeness * stability
		rawReadiness := (theoryPct*30.0 + mockRatio*50.0 + completenessRatio*20.0) * stabilityFactor
		readinessPercent = int(math.Round(math.Max(0, math.Min(100, rawReadiness))))

		readinessBasis = fmt.Sprintf(
			"Многофакторный расчёт: %d завершённых mock-тестов (теория %d%%, модальности %d/4, ориентир %d из %d, стабильность %.0f%%).",
			len(completedSessions), int(math.Round(theoryPct*100)), measuredCount, currentEstimate, goal.TargetScore, stabilityFactor*100,
		)
	}

	weeklyHours := float64(goal.DailyMinutes*7) / 60.0

	// Build dynamic daily tasks
	var tasks []models.DailyTask

	// Task 1: SRS Flashcards review
	srsState, _ := s.GetSRSState(ctx, userID)
	totalDue := 0
	if srsState != nil {
		totalDue = srsState.OverdueCount + srsState.DueTodayCount
	}

	if totalDue > 0 {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-srs",
			Type:             "srs",
			Title:            "Интервальное повторение AWL",
			Description:      fmt.Sprintf("К повторению сегодня: %d карточек академической лексики по алгоритму SuperMemo SM-2", totalDue),
			ActionURL:        "/practice/flashcards",
			Count:            totalDue,
			Priority:         "HIGH",
			EstimatedMinutes: 5 + minInt(totalDue/10, 10),
			Reason:           fmt.Sprintf("Пора повторить %d карточек: интервал SRS подошёл к концу.", totalDue),
			Completed:        false,
		})
	} else {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-srs",
			Type:             "srs",
			Title:            "Изучение новых слов AWL",
			Description:      "Все карточки на сегодня повторены! Изучите 10 новых терминов C1/C2",
			ActionURL:        "/practice/flashcards",
			Count:            10,
			Priority:         "MEDIUM",
			EstimatedMinutes: 10,
			Reason:           "Все карточки на сегодня повторены — добавьте новые термины, чтобы поддерживать словарный запас.",
			Completed:        true,
		})
	}

	// Task 2: Error Notebook Recall
	errorsList := preloadedErrors
	if errorsList == nil {
		errorsList, _ = s.storage.Study().GetErrors(ctx, userID)
	}
	unmasteredCount := 0
	for _, errItem := range errorsList {
		if !errItem.Mastered {
			unmasteredCount++
		}
	}

	if unmasteredCount > 0 {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-errors",
			Type:             "error_recall",
			Title:            "Тетрадь ошибок: повторная отработка",
			Description:      fmt.Sprintf("%d сложных заданий ждут решения (требуется 2 верных ответа подряд для усвоения)", unmasteredCount),
			ActionURL:        "/dashboard#errors",
			Count:            unmasteredCount,
			Priority:         "HIGH",
			EstimatedMinutes: 3 + minInt(unmasteredCount, 12),
			Reason:           fmt.Sprintf("%d ошибок ещё не закреплены двумя верными повторами.", unmasteredCount),
			Completed:        false,
		})
	}

	// Task 3: Targeted Weakest Skill Drill
	if strings.Contains(weakestSkill, "Speaking") {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-drill",
			Type:             "practice_drill",
			Title:            "Интенсив: Устная речь (Speaking)",
			Description:      "Отработайте упражнения Interactive Speaking и Speak About Photo для роста беглости (WPM) и диверсификации лексики",
			ActionURL:        "/practice",
			Priority:         "HIGH",
			EstimatedMinutes: 15,
			Reason:           "Speaking — самый слабый навык по последнему mock-тесту.",
			Completed:        false,
		})
	} else if strings.Contains(weakestSkill, "Writing") {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-drill",
			Type:             "practice_drill",
			Title:            "Интенсив: Академическое письмо (Writing)",
			Description:      "Напишите развернутый Writing Sample с использованием академических коннекторов и академического вокабуляра",
			ActionURL:        "/practice",
			Priority:         "HIGH",
			EstimatedMinutes: 15,
			Reason:           "Writing — самый слабый навык по последнему mock-тесту.",
			Completed:        false,
		})
	} else if strings.Contains(weakestSkill, "Reading") {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-drill",
			Type:             "practice_drill",
			Title:            "Интенсив: Чтение и C-Test (Reading)",
			Description:      "Пройдите тренировку Read and Complete для автоматизма восстановления морфем в академическом контексте",
			ActionURL:        "/practice",
			Priority:         "MEDIUM",
			EstimatedMinutes: 15,
			Reason:           "Reading — самый слабый навык по последнему mock-тесту.",
			Completed:        false,
		})
	} else if strings.Contains(weakestSkill, "Listening") {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-drill",
			Type:             "practice_drill",
			Title:            "Интенсив: Аудирование (Listening)",
			Description:      "Отработайте Listen and Type и Interactive Listening для точности восприятия речи и академических деталей",
			ActionURL:        "/practice",
			Priority:         "HIGH",
			EstimatedMinutes: 15,
			Reason:           "Listening — самый слабый навык по последнему mock-тесту.",
			Completed:        false,
		})
	} else {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-drill",
			Type:             "practice_drill",
			Title:            "Адаптивный контрольный тест DET",
			Description:      "Пройдите симулятор тестирования (13 типов заданий) для калибровки текущей готовности",
			ActionURL:        "/test",
			Priority:         "MEDIUM",
			EstimatedMinutes: 30,
			Reason:           "Пока нет завершённого mock-теста — полный прогон даст ориентир и выявит слабый навык.",
			Completed:        false,
		})
	}

	// Task 4: Theory Module
	completedSlugs := make(map[string]bool)
	for _, sl := range theoryProgress {
		completedSlugs[sl] = true
	}
	var nextLessonSlug string
	for _, sl := range allLessonSlugs {
		if !completedSlugs[sl] {
			nextLessonSlug = sl
			break
		}
	}

	if nextLessonSlug != "" {
		tasks = append(tasks, models.DailyTask{
			ID:               "task-theory",
			Type:             "theory",
			Title:            fmt.Sprintf("Урок теории: %s", nextLessonSlug),
			Description:      "Изучите формат, официальные рубрики оценки и типичные ловушки прокторов",
			ActionURL:        fmt.Sprintf("/theory/%s", nextLessonSlug),
			Priority:         "MEDIUM",
			EstimatedMinutes: 10,
			Reason:           "Следующий непройденный урок программы.",
			Completed:        false,
		})
	}

	// Status message
	statusMsg := fmt.Sprintf(
		"До намеченного экзамена осталось %d дн. При бюджете %d мин/день вы успеваете завершить полную программу.",
		daysRemaining, goal.DailyMinutes,
	)
	if currentEstimate > 0 && currentEstimate < goal.TargetScore {
		statusMsg += fmt.Sprintf(" Текущий ориентир: %d баллов. До целевого балла %d осталось набрать %d баллов.",
			currentEstimate, goal.TargetScore, goal.TargetScore-currentEstimate)
	}

	today := time.Now().UTC().Format("2006-01-02")
	completions, _ := s.storage.Study().GetPlanTaskCompletions(ctx, userID, today)
	for index := range tasks {
		if completedAt, ok := completions[tasks[index].ID]; ok {
			tasks[index].Completed = true
			tasks[index].CompletedAt = completedAt.Format(time.RFC3339)
		}
	}

	todayBudget := resolveTodayBudgetMinutes(goal, time.Now())
	tasks = fitTasksToBudget(tasks, todayBudget)
	estimatedRange := estimateScoreRange(completedSessions)
	projectedRange := projectTrajectory(completedSessions, goal.TargetScore, daysRemaining)
	nextBestAction := buildNextBestAction(errorsList, weakestSkill)

	return &models.StudyPlanResponse{
		Configured:         true,
		TargetScore:        goal.TargetScore,
		TargetDate:         goal.TargetDate,
		DaysRemaining:      daysRemaining,
		DailyMinutes:       goal.DailyMinutes,
		TodayBudgetMinutes: todayBudget,
		Timezone:           goal.Timezone,
		WeekdayMinutes:     goal.WeekdayMinutes,
		CurrentEstimate:    currentEstimate,
		WeakestSkill:       weakestSkill,
		WeeklyHoursNeeded:  weeklyHours,
		ReadinessAvailable: readinessAvailable,
		ReadinessPercent:   readinessPercent,
		ReadinessBasis:     readinessBasis,
		StatusMessage:      statusMsg,
		TasksToday:         tasks,
		EstimatedRange:     estimatedRange,
		ProjectedRange:     projectedRange,
		NextBestAction:     nextBestAction,
	}, nil
}

func resolveTodayBudgetMinutes(goal *models.UserGoal, now time.Time) int {
	if goal == nil {
		return 30
	}
	if len(goal.WeekdayMinutes) == 0 {
		return goal.DailyMinutes
	}
	loc := time.UTC
	if strings.TrimSpace(goal.Timezone) != "" {
		if loaded, err := time.LoadLocation(goal.Timezone); err == nil {
			loc = loaded
		}
	}
	key := strings.ToLower(now.In(loc).Weekday().String()[:3])
	if mins, ok := goal.WeekdayMinutes[key]; ok {
		return mins
	}
	return goal.DailyMinutes
}

// GetWeeklyStudyPlan builds a forward-looking 7-day study schedule in the
// learner's timezone, distributing due SM-2 errors, due vocabulary flashcards,
// weakest-skill drills, and a weekly mock checkpoint across weekday budgets.
func (s *StudyService) GetWeeklyStudyPlan(ctx context.Context, userID string) (*models.WeeklyPlanResponse, error) {
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	goal, err := s.GetGoals(ctx, userID)
	if err != nil {
		return nil, err
	}

	loc := time.UTC
	tzName := strings.TrimSpace(goal.Timezone)
	if tzName != "" {
		if loaded, loadErr := time.LoadLocation(tzName); loadErr == nil {
			loc = loaded
		} else {
			tzName = "UTC"
		}
	} else {
		tzName = "UTC"
	}

	nowLocal := time.Now().In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	userErrors, _ := s.storage.Study().GetErrors(ctx, userID)
	srsCards, _ := s.storage.Study().GetSRSCards(ctx, userID)
	analytics, _ := s.GetSkillAnalytics(ctx, userID)

	weakestSkill := "reading"
	skillRotation := []string{"reading", "listening", "writing", "speaking"}
	if analytics != nil && analytics.HasData && analytics.WeakestSkill != "" {
		low := strings.ToLower(analytics.WeakestSkill)
		switch {
		case strings.Contains(low, "listening"):
			weakestSkill = "listening"
		case strings.Contains(low, "writing"):
			weakestSkill = "writing"
		case strings.Contains(low, "speaking"):
			weakestSkill = "speaking"
		default:
			weakestSkill = "reading"
		}
		// Put weakest skill first so it gets extra slots during the week.
		rotated := []string{weakestSkill}
		for _, sk := range skillRotation {
			if sk != weakestSkill {
				rotated = append(rotated, sk)
			}
		}
		skillRotation = rotated
	}

	// Count due errors per YYYY-MM-DD (overdue errors are scheduled onto day 0).
	todayISO := todayStart.Format("2006-01-02")
	dueErrorsByDate := map[string]int{}
	for _, e := range userErrors {
		if e.Mastered {
			continue
		}
		if e.NextReviewAt == nil {
			dueErrorsByDate[todayISO]++
			continue
		}
		dueLocal := e.NextReviewAt.In(loc)
		dueDate := dueLocal.Format("2006-01-02")
		if dueDate <= todayISO {
			dueErrorsByDate[todayISO]++
		} else {
			dueErrorsByDate[dueDate]++
		}
	}

	// Count due SRS flashcards per YYYY-MM-DD (overdue cards onto day 0).
	dueSRSByDate := map[string]int{}
	for _, card := range srsCards {
		if card.DueDate == "" || card.DueDate <= todayISO {
			dueSRSByDate[todayISO]++
		} else {
			dueSRSByDate[card.DueDate]++
		}
	}

	drillForSkill := map[string]struct {
		title string
		url   string
	}{
		"reading":   {title: "Тренировка Reading (C-Test и выбор слов)", url: "/practice?drill=read-and-complete"},
		"listening": {title: "Тренировка Listening (аудио-диктант)", url: "/practice?drill=listen-and-type"},
		"writing":   {title: "Тренировка Writing (эссе и описание фото)", url: "/practice?drill=writing-inspector"},
		"speaking":  {title: "Тренировка Speaking (устный ответ с таймером)", url: "/practice?drill=speak-about-photo"},
	}

	days := make([]models.WeeklyPlanDay, 0, 7)
	weeklyBudget := 0
	totalPlanned := 0
	mockScheduled := false

	for offset := 0; offset < 7; offset++ {
		dayTime := todayStart.AddDate(0, 0, offset)
		dateISO := dayTime.Format("2006-01-02")
		weekdayKey := strings.ToLower(dayTime.Weekday().String()[:3])

		budget := goal.DailyMinutes
		if len(goal.WeekdayMinutes) > 0 {
			if custom, ok := goal.WeekdayMinutes[weekdayKey]; ok {
				budget = custom
			}
		}
		if budget < 0 {
			budget = 0
		}
		weeklyBudget += budget

		dueErrs := dueErrorsByDate[dateISO]
		dueSRS := dueSRSByDate[dateISO]
		focusSkill := skillRotation[offset%len(skillRotation)]
		if offset == 0 || offset == 3 {
			focusSkill = weakestSkill
		}

		dayTasks := []models.DailyTask{}
		planned := 0

		if budget == 0 {
			days = append(days, models.WeeklyPlanDay{
				Date:           dateISO,
				Weekday:        weekdayKey,
				BudgetMinutes:  0,
				PlannedMinutes: 0,
				IsRestDay:      true,
				FocusSkill:     focusSkill,
				DueErrorsCount: dueErrs,
				DueSRSCount:    dueSRS,
				Tasks:          dayTasks,
			})
			continue
		}

		// 1. Due SM-2 errors first
		if dueErrs > 0 && planned+8 <= budget {
			dayTasks = append(dayTasks, models.DailyTask{
				ID:               fmt.Sprintf("week-%s-errors", dateISO),
				Type:             "error_recall",
				Title:            fmt.Sprintf("Интервальный повтор ошибок (%d)", dueErrs),
				Description:      "Закройте ошибки по расписанию SM-2 (2 верных ответа подряд).",
				ActionURL:        "/dashboard#errors",
				Count:            dueErrs,
				Priority:         "HIGH",
				EstimatedMinutes: 8,
				Reason:           "Подошла дата интервального повторения из тетради ошибок.",
			})
			planned += 8
		}

		// 2. Due vocabulary SRS cards
		if dueSRS > 0 && planned+7 <= budget {
			dayTasks = append(dayTasks, models.DailyTask{
				ID:               fmt.Sprintf("week-%s-srs", dateISO),
				Type:             "srs",
				Title:            fmt.Sprintf("Повторение словаря SRS (%d)", dueSRS),
				Description:      "Академические карточки, запланированные на этот день.",
				ActionURL:        "/practice/flashcards",
				Count:            dueSRS,
				Priority:         "HIGH",
				EstimatedMinutes: 7,
				Reason:           "Поддержание словарного запаса по кривой забывания.",
			})
			planned += 7
		}

		// 3. Weekly mock checkpoint on day 5/6 when budget allows
		if !mockScheduled && offset >= 5 && budget-planned >= 35 {
			dayTasks = append(dayTasks, models.DailyTask{
				ID:               fmt.Sprintf("week-%s-mock", dateISO),
				Type:             "mock_test",
				Title:            "Контрольный пробный экзамен DET",
				Description:      "Проверка прогресса по 4 навыкам и обновление ML-профиля.",
				ActionURL:        "/test",
				Priority:         "HIGH",
				EstimatedMinutes: 35,
				Reason:           "Еженедельный срез уровня и калибровка прогноза балла.",
			})
			planned += 35
			mockScheduled = true
		}

		// 4. Primary skill drill fitting remaining time
		rem := budget - planned
		if rem >= 10 {
			drill := drillForSkill[focusSkill]
			drillMins := rem
			if drillMins > 20 {
				drillMins = 20
			}
			dayTasks = append(dayTasks, models.DailyTask{
				ID:               fmt.Sprintf("week-%s-drill", dateISO),
				Type:             "practice_drill",
				Title:            drill.title,
				Description:      "Персональный подбор упражнений с учётом ML-рейтинга.",
				ActionURL:        drill.url,
				Priority:         "MEDIUM",
				EstimatedMinutes: drillMins,
				Reason:           fmt.Sprintf("Целевой фокус дня: навык %s.", strings.ToUpper(focusSkill[:1])+focusSkill[1:]),
			})
			planned += drillMins
		}

		// 5. Optional theory or second drill if room left
		if budget-planned >= 10 {
			extraMins := budget - planned
			if extraMins > 15 {
				extraMins = 15
			}
			dayTasks = append(dayTasks, models.DailyTask{
				ID:               fmt.Sprintf("week-%s-theory", dateISO),
				Type:             "theory",
				Title:            "Урок стратегии и разбор примеров",
				Description:      "Закрепление правил и типичных ловушек экзамена.",
				ActionURL:        "/theory",
				Priority:         "LOW",
				EstimatedMinutes: extraMins,
				Reason:           "Оптимальное использование оставшегося дневного бюджета времени.",
			})
			planned += extraMins
		}

		totalPlanned += planned
		days = append(days, models.WeeklyPlanDay{
			Date:           dateISO,
			Weekday:        weekdayKey,
			BudgetMinutes:  budget,
			PlannedMinutes: planned,
			IsRestDay:      false,
			FocusSkill:     focusSkill,
			DueErrorsCount: dueErrs,
			DueSRSCount:    dueSRS,
			Tasks:          dayTasks,
		})
	}

	return &models.WeeklyPlanResponse{
		Configured:          true,
		StartDate:           todayStart.Format("2006-01-02"),
		EndDate:             todayStart.AddDate(0, 0, 6).Format("2006-01-02"),
		Timezone:            tzName,
		TargetScore:         goal.TargetScore,
		TargetDate:          goal.TargetDate,
		WeeklyBudgetMinutes: weeklyBudget,
		TotalPlannedMinutes: totalPlanned,
		WeakestSkill:        weakestSkill,
		Days:                days,
	}, nil
}

// GetAIUsage aggregates provider calls for the admin dashboard. Prices are
// configured per million tokens; without prices only token counts are shown.
func (s *StudyService) GetAIUsage(ctx context.Context, days int) (*models.AIUsageSummary, error) {
	if days <= 0 || days > 90 {
		days = 7
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	rows, err := s.storage.Study().AIUsageSummary(ctx, since)
	if err != nil {
		return nil, err
	}

	inputPrice := envFloat("AI_PRICE_INPUT_PER_1M", 0)
	outputPrice := envFloat("AI_PRICE_OUTPUT_PER_1M", 0)
	ttsPrice := envFloat("AI_PRICE_TTS_PER_REQUEST", 0)
	summary := &models.AIUsageSummary{
		Days:     days,
		Currency: envOrString("AI_PRICE_CURRENCY", "USD"),
		Rows:     rows,
	}
	for index := range summary.Rows {
		row := &summary.Rows[index]
		if row.Kind == "tts" {
			// SpeechKit bills per synthesis request in the Yandex AI Studio
			// invoice, not per token.
			row.Cost = float64(row.Calls) * ttsPrice
		} else {
			row.Cost = (float64(row.PromptTokens)*inputPrice + float64(row.CompletionTokens)*outputPrice) / 1_000_000
		}
		summary.PromptTokens += row.PromptTokens
		summary.CompletionTokens += row.CompletionTokens
		summary.Calls += row.Calls
		summary.Cost += row.Cost
	}
	return summary, nil
}

// ExportUserData builds a complete, credential-free GDPR/privacy export for the user.
func (s *StudyService) ExportUserData(ctx context.Context, userID string) (map[string]interface{}, error) {
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	user, err := s.storage.Users().GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	goal, _ := s.storage.Study().GetGoals(ctx, userID)
	sessions, _ := s.catService.GetUserSessions(ctx, userID)
	errorsList, _ := s.GetErrors(ctx, userID)
	srsState, _ := s.GetSRSState(ctx, userID)
	xpProfile, _ := s.GetXPProfile(ctx, userID)
	certs, _ := s.storage.Certificates().GetByUserID(ctx, userID)
	consent, _ := s.storage.Users().GetCalibrationConsent(ctx, userID)
	digestPref, _ := s.storage.Users().GetEmailDigestEnabled(ctx, userID)

	return map[string]interface{}{
		"exportedAt":   time.Now().UTC().Format(time.RFC3339),
		"user":         user,
		"goal":         goal,
		"sessions":     sessions,
		"errors":       errorsList,
		"srs":          srsState,
		"xp":           xpProfile,
		"certificates": certs,
		"consent":      consent,
		"emailDigest":  digestPref,
	}, nil
}

func classifyShortlistTier(minScore int, checkedAt string, est *models.ScoreRange) string {
	if minScore <= 0 || strings.TrimSpace(checkedAt) == "" {
		return "unverified"
	}
	if est == nil || est.High <= 0 {
		return "needs_baseline"
	}
	if est.High < minScore {
		return "reach"
	}
	if est.Low >= minScore {
		return "safety"
	}
	return "target"
}

func (s *StudyService) GetShortlist(ctx context.Context, userID string) (*models.ShortlistResponse, error) {
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	items, err := s.storage.Study().ListShortlist(ctx, userID)
	if err != nil {
		return nil, err
	}
	sessions, _ := s.catService.GetUserSessions(ctx, userID)
	var completed []models.TestSession
	for _, sess := range sessions {
		if sess.Status == "COMPLETED" && intVal(sess.OverallScore) > 0 {
			completed = append(completed, sess)
		}
	}
	sort.Slice(completed, func(i, j int) bool {
		return timeVal(completed[i].CompletedAt).After(timeVal(completed[j].CompletedAt))
	})
	estRange := estimateScoreRange(completed)
	for i := range items {
		items[i].Tier = classifyShortlistTier(items[i].MinScore, items[i].RequirementCheckedAt, estRange)
	}
	return &models.ShortlistResponse{
		Items:          items,
		EstimatedRange: estRange,
	}, nil
}

func (s *StudyService) SaveShortlistItem(ctx context.Context, userID string, req models.SaveShortlistRequest) (*models.ShortlistItem, error) {
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	if strings.TrimSpace(req.InstitutionID) == "" || strings.TrimSpace(req.InstitutionName) == "" {
		return nil, errors.New("institutionId and institutionName are required")
	}
	item := &models.ShortlistItem{
		UserID:               userID,
		InstitutionID:        strings.TrimSpace(req.InstitutionID),
		InstitutionName:      strings.TrimSpace(req.InstitutionName),
		Country:              strings.TrimSpace(req.Country),
		MinScore:             req.MinScore,
		RequirementSource:    strings.TrimSpace(req.RequirementSource),
		RequirementCheckedAt: strings.TrimSpace(req.RequirementCheckedAt),
		Notes:                strings.TrimSpace(req.Notes),
		CreatedAt:            time.Now().UTC(),
	}
	if err := s.storage.Study().SaveShortlistItem(ctx, item); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *StudyService) RemoveShortlistItem(ctx context.Context, userID, institutionID string) error {
	if userID == "" || strings.TrimSpace(institutionID) == "" {
		return errors.New("institutionId is required")
	}
	return s.storage.Study().RemoveShortlistItem(ctx, userID, strings.TrimSpace(institutionID))
}

// GetPlacement returns the estimated level from the most recent completed
// diagnostic. It is the onboarding placement test: no extra schema, the short
// server-driven diagnostic is the source of truth.
func (s *StudyService) GetPlacement(ctx context.Context, userID string) (*models.PlacementResult, error) {
	if s.catService == nil || userID == "" {
		return &models.PlacementResult{Available: false}, nil
	}
	sessions, err := s.catService.GetUserSessions(ctx, userID)
	if err != nil {
		return nil, err
	}

	var latest *models.TestSession
	for index := range sessions {
		session := sessions[index]
		if session.Mode != "diagnostic" || session.Status != "COMPLETED" || session.CompletedAt == nil {
			continue
		}
		if latest == nil || session.CompletedAt.After(*latest.CompletedAt) {
			latest = &session
		}
	}
	if latest == nil {
		return &models.PlacementResult{Available: false}, nil
	}

	level := latest.DifficultyLevel
	if level == "" {
		level = "B1"
	}
	return &models.PlacementResult{
		Available:   true,
		Level:       level,
		Overall:     intVal(latest.OverallScore),
		CompletedAt: latest.CompletedAt.Format("2006-01-02"),
		SessionID:   latest.ID,
	}, nil
}

// --- Server-side XP ledger and leagues ---

// leagueThresholds are ordered from the highest league to Bronze. The league
// is fully reproducible from the ledger: weekly XP is the only input.
var leagueThresholds = []struct {
	Name string
	Min  int
}{
	{"Diamond", 1500},
	{"Platinum", 700},
	{"Gold", 300},
	{"Silver", 100},
	{"Bronze", 0},
}

// AwardXP records a reward once per idempotency key.
func (s *StudyService) AwardXP(ctx context.Context, userID, eventType, idempotencyKey string, xp int) (bool, error) {
	if strings.TrimSpace(idempotencyKey) == "" {
		return false, errors.New("idempotency key is required")
	}
	if xp <= 0 {
		return false, errors.New("xp must be positive")
	}
	event := &models.XPEvent{
		ID:             uuid.NewString(),
		UserID:         userID,
		EventType:      eventType,
		IdempotencyKey: idempotencyKey,
		XP:             xp,
		Metadata:       []byte(`{}`),
		CreatedAt:      time.Now().UTC(),
	}
	return s.storage.Study().AwardXP(ctx, event)
}

// GetXPProfile builds the retention view from the ledger.
func (s *StudyService) GetXPProfile(ctx context.Context, userID string) (*models.XPProfile, error) {
	total, err := s.storage.Study().XPTotal(ctx, userID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	weekStart := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	weekStart = time.Date(weekStart.Year(), weekStart.Month(), weekStart.Day(), 0, 0, 0, 0, time.UTC)

	weekly, err := s.storage.Study().XPBetween(ctx, userID, weekStart, now.Add(time.Minute))
	if err != nil {
		return nil, err
	}

	profile := &models.XPProfile{
		Total:     total,
		Weekly:    weekly,
		WeekStart: weekStart.Format("2006-01-02"),
		History:   []models.XPEvent{},
	}
	for _, league := range leagueThresholds {
		if weekly >= league.Min {
			profile.League = league.Name
			break
		}
	}
	if profile.League == "" {
		profile.League = "Bronze"
	}
	for index := len(leagueThresholds) - 1; index >= 0; index-- {
		league := leagueThresholds[index]
		if league.Min > weekly {
			profile.NextLeague = league.Name
			profile.NextAt = league.Min
			break
		}
	}

	profile.LeagueBasis = fmt.Sprintf(
		"Лига считается по XP за текущую неделю (с понедельника 00:00 UTC, начало %s). Повторное событие с тем же ключом награду не начисляет.",
		weekStart.Format("2006-01-02"),
	)

	if history, err := s.storage.Study().XPHistory(ctx, userID, 20); err == nil {
		profile.History = history
	}
	return profile, nil
}

// --- Error Notebook with 2-Recall Cycle ---

func (s *StudyService) GetErrors(ctx context.Context, userID string) ([]models.UserErrorItem, error) {
	items, err := s.storage.Study().GetErrors(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		humanizeStoredError(&items[i])
	}
	return items, nil
}

func humanizeStoredError(item *models.UserErrorItem) {
	if item == nil {
		return
	}
	if value := humanizeAnswer(item.QuestionType, json.RawMessage(item.CorrectAnswer)); value != "" {
		item.CorrectAnswer = value
	}
	if value := humanizeAnswer(item.QuestionType, json.RawMessage(item.UserAnswer)); value != "" {
		item.UserAnswer = value
	}
}

func (s *StudyService) SaveError(ctx context.Context, userID string, req models.SaveErrorRequest) (*models.UserErrorItem, error) {
	if strings.TrimSpace(req.Prompt) == "" || strings.TrimSpace(req.CorrectAnswer) == "" {
		return nil, errors.New("prompt and correctAnswer are required")
	}

	now := time.Now().UTC()
	skill := strings.TrimSpace(req.Skill)
	if skill == "" {
		skill = MapQuestionTypeToSkill(req.QuestionType)
	}

	// Deduplicate active identical unmastered errors
	existing, _ := s.storage.Study().GetErrors(ctx, userID)
	for i := range existing {
		e := existing[i]
		if e.Prompt == req.Prompt && e.CorrectAnswer == req.CorrectAnswer && !e.Mastered {
			updated := false
			if e.QuestionID == "" && req.QuestionID != "" {
				e.QuestionID = req.QuestionID
				updated = true
			}
			if e.Skill == "" && skill != "" {
				e.Skill = skill
				updated = true
			}
			if e.NextReviewAt == nil {
				e.NextReviewAt = &now
				updated = true
			}
			if updated {
				_ = s.storage.Study().SaveError(ctx, &e)
			}
			return &e, nil
		}
	}

	category := req.ErrorCategory
	if category == "" {
		category = DeduceErrorCategory(req.QuestionType, req.Explanation)
	}
	rule := req.ErrorRule
	if rule == "" {
		rule = DeduceErrorRule(category, req.Explanation)
	}
	variants := req.ContextVariants
	if len(variants) == 0 {
		variants = GenerateContextVariants(category, req.Prompt, req.CorrectAnswer, rule)
	}

	item := &models.UserErrorItem{
		ID:                   "err-" + uuid.NewString(),
		UserID:               userID,
		QuestionID:           req.QuestionID,
		QuestionType:         req.QuestionType,
		Skill:                skill,
		Prompt:               req.Prompt,
		UserAnswer:           req.UserAnswer,
		CorrectAnswer:        req.CorrectAnswer,
		Explanation:          req.Explanation,
		ErrorCategory:        category,
		ErrorRule:            rule,
		ContextVariants:      variants,
		ConsecutiveSuccesses: 0,
		AttemptsCount:        1,
		Mastered:             false,
		IntervalDays:         1,
		EasinessFactor:       2.5,
		NextReviewAt:         &now,
		CreatedAt:            now,
	}

	if err := s.storage.Study().SaveError(ctx, item); err != nil {
		return nil, fmt.Errorf("failed to save error item: %w", err)
	}

	return item, nil
}

// applyErrorSM2 computes the next SM-2 spaced repetition interval for an error
// notebook item while keeping the 2-Recall mastery criterion intact.
func applyErrorSM2(item *models.UserErrorItem, isCorrect bool, now time.Time) {
	if item.EasinessFactor < 1.3 {
		item.EasinessFactor = 2.5
	}
	if item.IntervalDays < 1 {
		item.IntervalDays = 1
	}
	if isCorrect {
		q := 4.0
		if item.ConsecutiveSuccesses >= 2 {
			q = 5.0
		}
		ef := item.EasinessFactor + (0.1 - (5.0-q)*(0.08+(5.0-q)*0.02))
		if ef < 1.3 {
			ef = 1.3
		}
		item.EasinessFactor = math.Round(ef*100) / 100
		switch {
		case item.ConsecutiveSuccesses <= 1:
			item.IntervalDays = 1
		case item.ConsecutiveSuccesses == 2:
			item.IntervalDays = 6
		default:
			next := int(math.Round(float64(item.IntervalDays) * item.EasinessFactor))
			if next < 6 {
				next = 6
			}
			item.IntervalDays = next
		}
	} else {
		ef := item.EasinessFactor - 0.2
		if ef < 1.3 {
			ef = 1.3
		}
		item.EasinessFactor = math.Round(ef*100) / 100
		item.IntervalDays = 1
	}
	nextReview := now.AddDate(0, 0, item.IntervalDays)
	item.NextReviewAt = &nextReview
}

func (s *StudyService) RecallError(ctx context.Context, userID, errorID, answer string) (*models.RecallErrorResponse, error) {
	item, err := s.storage.Study().GetErrorByID(ctx, userID, errorID)
	if err != nil {
		return nil, errors.New("error item not found")
	}
	humanizeStoredError(item)
	if item.Skill == "" {
		item.Skill = MapQuestionTypeToSkill(item.QuestionType)
	}

	cleanAnswer := normalizeRecallAnswer(answer)
	cleanCorrect := normalizeRecallAnswer(item.CorrectAnswer)

	isCorrect := cleanAnswer != "" && cleanAnswer == cleanCorrect
	now := time.Now().UTC()
	item.LastReviewedAt = &now
	item.AttemptsCount++

	if isCorrect {
		item.ConsecutiveSuccesses++
		applyErrorSM2(item, true, now)
		if item.ConsecutiveSuccesses >= 2 {
			item.Mastered = true
			if err := s.storage.Study().SaveError(ctx, item); err != nil {
				return nil, err
			}
			return &models.RecallErrorResponse{
				Success:              true,
				ConsecutiveSuccesses: item.ConsecutiveSuccesses,
				Mastered:             true,
				IntervalDays:         item.IntervalDays,
				EasinessFactor:       item.EasinessFactor,
				NextReviewAt:         item.NextReviewAt,
				CorrectAnswer:        item.CorrectAnswer,
				Explanation:          item.Explanation,
				Message:              fmt.Sprintf("Отлично! Ошибка успешно усвоена (2 верных повторения подряд). Следующее контрольное повторение через %d дн.", item.IntervalDays),
			}, nil
		}

		item.Mastered = false
		if len(item.ContextVariants) == 0 {
			item.ContextVariants = GenerateContextVariants(item.ErrorCategory, item.Prompt, item.CorrectAnswer, item.ErrorRule)
		}
		if err := s.storage.Study().SaveError(ctx, item); err != nil {
			return nil, err
		}
		transferPrompt := ""
		transferHint := ""
		if len(item.ContextVariants) > 0 {
			transferPrompt = item.ContextVariants[0].Prompt
			transferHint = item.ContextVariants[0].Explanation
		}
		return &models.RecallErrorResponse{
			Success:              true,
			ConsecutiveSuccesses: item.ConsecutiveSuccesses,
			Mastered:             false,
			IntervalDays:         item.IntervalDays,
			EasinessFactor:       item.EasinessFactor,
			NextReviewAt:         item.NextReviewAt,
			CorrectAnswer:        item.CorrectAnswer,
			Explanation:          item.Explanation,
			TransferPrompt:       transferPrompt,
			TransferHint:         transferHint,
			Message:              "Верно! Для закрепления перенесите слово в новый контекст на втором шаге (1 из 2).",
		}, nil
	}

	// Incorrect answer: reset consecutive successes to 0 and SM-2 interval to 1 day
	item.ConsecutiveSuccesses = 0
	item.Mastered = false
	applyErrorSM2(item, false, now)
	if err := s.storage.Study().SaveError(ctx, item); err != nil {
		return nil, err
	}

	return &models.RecallErrorResponse{
		Success:              false,
		ConsecutiveSuccesses: 0,
		Mastered:             false,
		IntervalDays:         item.IntervalDays,
		EasinessFactor:       item.EasinessFactor,
		NextReviewAt:         item.NextReviewAt,
		CorrectAnswer:        item.CorrectAnswer,
		Explanation:          item.Explanation,
		Message:              fmt.Sprintf("Неверно. Правильный ответ: %s. Повтор запланирован на завтра.", item.CorrectAnswer),
	}, nil
}

func (s *StudyService) DeleteError(ctx context.Context, userID, errorID string) error {
	return s.storage.Study().DeleteError(ctx, userID, errorID)
}

// --- Daily activity & server-owned streak ---

func (s *StudyService) GetStreak(ctx context.Context, userID string, utcOffsetMinutes int) (*models.UserStreak, error) {
	dates, err := s.storage.Study().GetActivityDates(ctx, userID, 365)
	if err != nil {
		return nil, fmt.Errorf("failed to load activity: %w", err)
	}
	if len(dates) == 0 {
		return &models.UserStreak{StreakDays: 0, LastActiveDate: ""}, nil
	}

	active := map[string]bool{}
	for _, date := range dates {
		active[date] = true
	}

	if utcOffsetMinutes < -14*60 || utcOffsetMinutes > 14*60 {
		utcOffsetMinutes = 0
	}
	today := time.Now().UTC().Add(time.Duration(utcOffsetMinutes) * time.Minute)
	start := today
	if !active[today.Format("2006-01-02")] {
		yesterday := today.AddDate(0, 0, -1)
		if !active[yesterday.Format("2006-01-02")] {
			return &models.UserStreak{StreakDays: 0, LastActiveDate: dates[0]}, nil
		}
		start = yesterday
	}

	streak := 0
	for day := start; active[day.Format("2006-01-02")]; day = day.AddDate(0, 0, -1) {
		streak++
	}
	return &models.UserStreak{StreakDays: streak, LastActiveDate: dates[0]}, nil
}

func (s *StudyService) RecordActivity(ctx context.Context, userID, source string, utcOffsetMinutes int) (*models.UserStreak, error) {
	if strings.TrimSpace(source) == "" {
		source = "app"
	}
	if utcOffsetMinutes < -14*60 || utcOffsetMinutes > 14*60 {
		utcOffsetMinutes = 0
	}
	today := time.Now().UTC().Add(time.Duration(utcOffsetMinutes) * time.Minute).Format("2006-01-02")
	if err := s.storage.Study().RecordActivity(ctx, userID, today, source); err != nil {
		return nil, fmt.Errorf("failed to record activity: %w", err)
	}
	return s.GetStreak(ctx, userID, utcOffsetMinutes)
}

// --- Spaced Repetition (SRS) Engine ---

func (s *StudyService) GetSRSState(ctx context.Context, userID string) (*models.SRSStateResponse, error) {
	stats, err := s.storage.Study().GetSRSStats(ctx, userID)
	if err != nil || stats == nil {
		stats = &models.SRSStats{StreakDays: 0, LastStudiedDate: "", TotalReviewed: 0}
	}

	cards, err := s.storage.Study().GetSRSCards(ctx, userID)
	if err != nil || cards == nil {
		cards = make(map[string]models.SRSCardProgress)
	}

	todayStr := time.Now().UTC().Format("2006-01-02")
	overdueCount := 0
	dueTodayCount := 0
	totalLearned := 0

	for _, card := range cards {
		if card.DueDate < todayStr {
			overdueCount++
		} else if card.DueDate == todayStr {
			dueTodayCount++
		}
		if card.Repetitions >= 3 {
			totalLearned++
		}
	}

	return &models.SRSStateResponse{
		Stats:         *stats,
		Cards:         cards,
		OverdueCount:  overdueCount,
		DueTodayCount: dueTodayCount,
		TotalLearned:  totalLearned,
	}, nil
}

func (s *StudyService) ReviewSRSCard(ctx context.Context, userID string, req models.ReviewSRSCardRequest) (*models.ReviewSRSCardResponse, error) {
	if req.CardID == "" {
		return nil, errors.New("cardId is required")
	}
	if len(req.CardID) > 100 {
		return nil, errors.New("cardId is invalid")
	}
	if _, err := s.storage.Vocabulary().GetByID(ctx, req.CardID); err != nil {
		return nil, errors.New("cardId does not exist in the published vocabulary")
	}
	if req.Quality < 1 || req.Quality > 5 {
		req.Quality = 4 // Default Good
	}

	var resp *models.ReviewSRSCardResponse
	err := s.storage.Sessions().WithUserLock(ctx, userID, func(ctx context.Context) error {
		// Serialize per user to prevent concurrent review increments and XP cap bypass.
		cards, _ := s.storage.Study().GetSRSCards(ctx, userID)
		existing, exists := cards[req.CardID]

		intervalDays := 1
		repetitions := 0
		easinessFactor := 2.5

		if exists {
			intervalDays = existing.IntervalDays
			repetitions = existing.Repetitions
			easinessFactor = existing.EasinessFactor
		}

		// SuperMemo SM-2 Algorithm
		if req.Quality < 3 {
			repetitions = 0
			intervalDays = 1
		} else {
			if repetitions == 0 {
				intervalDays = 1
			} else if repetitions == 1 {
				intervalDays = 6
			} else {
				intervalDays = int(math.Round(float64(intervalDays) * easinessFactor))
				if intervalDays < 1 {
					intervalDays = 1
				}
			}
			repetitions++
		}

		// Update EF
		qDiff := float64(5 - req.Quality)
		easinessFactor = easinessFactor + (0.1 - qDiff*(0.08+qDiff*0.02))
		if easinessFactor < 1.3 {
			easinessFactor = 1.3
		}

		now := time.Now().UTC()
		nextDueDate := now.AddDate(0, 0, intervalDays).Format("2006-01-02")

		// Update streak honestly
		stats, _ := s.storage.Study().GetSRSStats(ctx, userID)
		if stats == nil {
			stats = &models.SRSStats{StreakDays: 0, LastStudiedDate: "", TotalReviewed: 0}
		}

		todayStr := now.Format("2006-01-02")
		yesterdayStr := now.AddDate(0, 0, -1).Format("2006-01-02")

		if stats.LastStudiedDate == todayStr {
			if stats.StreakDays == 0 {
				stats.StreakDays = 1
			}
		} else if stats.LastStudiedDate == yesterdayStr {
			stats.StreakDays++
		} else {
			stats.StreakDays = 1
		}

		stats.LastStudiedDate = todayStr
		stats.TotalReviewed++

		cardProgress := &models.SRSCardProgress{
			CardID:         req.CardID,
			IntervalDays:   intervalDays,
			Repetitions:    repetitions,
			EasinessFactor: easinessFactor,
			DueDate:        nextDueDate,
			LastReviewedAt: now,
		}

		if err := s.storage.Study().SaveSRSCard(ctx, userID, cardProgress); err != nil {
			return fmt.Errorf("failed to save card progress: %w", err)
		}

		if err := s.storage.Study().SaveSRSStats(ctx, userID, stats); err != nil {
			return fmt.Errorf("failed to save srs stats: %w", err)
		}

		_ = s.storage.Study().RecordActivity(ctx, userID, todayStr, "srs")
		_ = s.CompletePlanTaskWithSource(ctx, userID, "task-srs", todayStr, "srs_review")
		if s.srsXPAwardAllowed(ctx, userID) {
			_, _ = s.AwardXP(ctx, userID, "srs", "srs:"+req.CardID+":"+todayStr, 5)
		}
		emitLearningEvent(ctx, s.storage.Study(), userID, "srs_reviewed", "srs:"+req.CardID+":"+todayStr, map[string]any{
			"cardId": req.CardID,
		})

		resp = &models.ReviewSRSCardResponse{
			CardID:         req.CardID,
			IntervalDays:   intervalDays,
			Repetitions:    repetitions,
			EasinessFactor: easinessFactor,
			DueDate:        nextDueDate,
			StreakDays:     stats.StreakDays,
			TotalReviewed:  stats.TotalReviewed,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *StudyService) srsXPAwardAllowed(ctx context.Context, userID string) bool {
	const maxDailyAwards = 20
	history, err := s.storage.Study().XPHistory(ctx, userID, 300)
	if err != nil {
		return false
	}
	dayStart := time.Now().UTC().Truncate(24 * time.Hour)
	awards := 0
	for _, event := range history {
		if event.EventType == "srs" && !event.CreatedAt.Before(dayStart) {
			awards++
		}
	}
	return awards < maxDailyAwards
}

func (s *StudyService) dailyXPAllowed(ctx context.Context, userID, eventType string, maxDailyXP int) bool {
	history, err := s.storage.Study().XPHistory(ctx, userID, 300)
	if err != nil {
		return false
	}
	dayStart := time.Now().UTC().Truncate(24 * time.Hour)
	earned := 0
	for _, event := range history {
		if event.EventType == eventType && !event.CreatedAt.Before(dayStart) {
			earned += event.XP
		}
	}
	return earned < maxDailyXP
}

// --- Skill Analytics & 4 Modalities Breakdown ---

func (s *StudyService) GetSkillAnalytics(ctx context.Context, userID string) (*models.SkillAnalyticsResponse, error) {
	sessions, err := s.catService.GetUserSessions(ctx, userID)
	if err != nil {
		return nil, err
	}

	var completed []models.TestSession
	for _, sess := range sessions {
		if sess.Status == "COMPLETED" && intVal(sess.OverallScore) > 0 {
			completed = append(completed, sess)
		}
	}

	if len(completed) == 0 {
		return &models.SkillAnalyticsResponse{
			HasData:         false,
			LatestOverall:   0,
			BestOverall:     0,
			Modalities:      make(map[string]models.ModalityScore),
			Subscores:       models.IntegratedSubscores{},
			WeakestSkill:    "Нет данных",
			Recommendations: []string{"Пройдите полный контрольный тест (13 типов заданий) для расчета точных сабскоров."},
			History:         []models.SkillAttemptHistory{},
		}, nil
	}

	// Sort chronologically ascending by completion time for history
	sort.Slice(completed, func(i, j int) bool {
		return timeVal(completed[i].CompletedAt).Before(timeVal(completed[j].CompletedAt))
	})

	var history []models.SkillAttemptHistory
	bestOverall := 0
	for _, sess := range completed {
		score := intVal(sess.OverallScore)
		if score > bestOverall {
			bestOverall = score
		}
		history = append(history, models.SkillAttemptHistory{
			SessionID: sess.ID,
			Date:      timeVal(sess.CompletedAt).Format("02.01.2006"),
			Overall:   score,
			Modalities: map[string]int{
				"reading":   intVal(sess.ReadingScore),
				"listening": intVal(sess.ListeningScore),
				"writing":   intVal(sess.WritingScore),
				"speaking":  intVal(sess.SpeakingScore),
			},
			Subscores: models.IntegratedSubscores{
				Literacy:      intVal(sess.LiteracyScore),
				Comprehension: intVal(sess.ComprehensionScore),
				Production:    intVal(sess.ProductionScore),
				Conversation:  intVal(sess.ConversationScore),
			},
		})
	}

	// Latest session is the last in chronological order
	latest := completed[len(completed)-1]

	calcCEFR := func(score int) string {
		if score >= 135 {
			return "C1/C2"
		} else if score >= 115 {
			return "B2"
		} else if score >= 85 {
			return "B1"
		} else if score >= 55 {
			return "A2"
		}
		return "A1"
	}

	modalityStatus := func(score int) string {
		if score <= 0 {
			return "NOT_MEASURED"
		}
		return "VERIFIED"
	}
	modalities := map[string]models.ModalityScore{
		"reading": {
			Score:          intVal(latest.ReadingScore),
			CEFR:           calcCEFR(intVal(latest.ReadingScore)),
			QuestionsCount: 4,
			Status:         modalityStatus(intVal(latest.ReadingScore)),
		},
		"listening": {
			Score:          intVal(latest.ListeningScore),
			CEFR:           calcCEFR(intVal(latest.ListeningScore)),
			QuestionsCount: 3,
			Status:         modalityStatus(intVal(latest.ListeningScore)),
		},
		"writing": {
			Score:          intVal(latest.WritingScore),
			CEFR:           calcCEFR(intVal(latest.WritingScore)),
			QuestionsCount: 3,
			Status:         modalityStatus(intVal(latest.WritingScore)),
		},
		"speaking": {
			Score:          intVal(latest.SpeakingScore),
			CEFR:           calcCEFR(intVal(latest.SpeakingScore)),
			QuestionsCount: 4,
			Status:         modalityStatus(intVal(latest.SpeakingScore)),
		},
	}

	// Identify weakest measured modality (skip unmeasured 0s when any modality has > 0)
	weakest := "speaking"
	lowestScore := math.MaxInt32
	for _, key := range []string{"speaking", "writing", "reading", "listening"} {
		sc := modalities[key].Score
		if sc > 0 && sc < lowestScore {
			lowestScore = sc
			weakest = key
		}
	}
	if lowestScore == math.MaxInt32 {
		weakest = "speaking"
	}

	var recs []string
	switch weakest {
	case "speaking":
		recs = append(recs,
			"Ваш устный блок (Speaking) является главным фактором ограничения общего балла.",
			"Ежедневно тренируйте темп речи: стремитесь к 100-130 WPM в Speak About Photo и Interactive Speaking.",
			"Используйте вводные фразы и слова-связки ('Furthermore', 'Consequently', 'In particular').",
		)
	case "writing":
		recs = append(recs,
			"Секция Writing требует увеличения объема и академической лексики.",
			"В Writing Sample пишите не менее 100-120 слов за 5 минут, развивая 2-3 логических аргумента.",
			"Обогащайте текст терминами из Academic Word List (AWL).",
		)
	case "reading":
		recs = append(recs,
			"В блоке Reading обратите внимание на точность восстановления приставок и суффиксов в C-Test.",
			"Повторите грамматические структуры сложных придаточных предложений в интерактивном чтении.",
		)
	case "listening":
		recs = append(recs,
			"В блоке Listening тренируйте орфографию под диктовку (Listen & Type).",
			"Потренируйтесь удерживать в памяти контекст диалога в Interactive Listening.",
		)
	}

	return &models.SkillAnalyticsResponse{
		HasData:       true,
		LatestOverall: intVal(latest.OverallScore),
		BestOverall:   bestOverall,
		Modalities:    modalities,
		Subscores: models.IntegratedSubscores{
			Literacy:      intVal(latest.LiteracyScore),
			Comprehension: intVal(latest.ComprehensionScore),
			Production:    intVal(latest.ProductionScore),
			Conversation:  intVal(latest.ConversationScore),
		},
		WeakestSkill:    weakest,
		Recommendations: recs,
		History:         history,
	}, nil
}

func (s *StudyService) CompletePlanTask(ctx context.Context, userID, taskID string) error {
	allowed := map[string]bool{
		"task-srs": true, "task-errors": true, "task-drill": true,
		"task-theory": true, "task-mock": true,
	}
	if !allowed[taskID] {
		return errors.New("unknown plan task")
	}

	today := time.Now().UTC().Format("2006-01-02")
	return s.CompletePlanTaskWithSource(ctx, userID, taskID, today, "manual")
}

func (s *StudyService) CompletePlanTaskWithSource(ctx context.Context, userID, taskID, today, source string) error {
	if err := s.storage.Study().CompletePlanTask(ctx, userID, taskID, today, source); err != nil {
		return err
	}
	// Plan-task completion is a bookkeeping flag. XP comes only from domain
	// events (practice, SRS, lesson, mock) so a checkbox cannot farm the league.
	return nil
}

func (s *StudyService) GetWeeklyReport(ctx context.Context, userID string) (*models.WeeklyReport, error) {
	now := time.Now().UTC()
	weekStart := now.Truncate(24 * time.Hour).AddDate(0, 0, -6)
	report := &models.WeeklyReport{
		WeekStart:       weekStart.Format("2006-01-02"),
		WeekEnd:         now.Format("2006-01-02"),
		Recommendations: []string{},
	}

	dates, _ := s.storage.Study().GetActivityDates(ctx, userID, 7)
	for _, date := range dates {
		parsed, err := time.Parse("2006-01-02", date)
		if err == nil && !parsed.Before(weekStart) {
			report.StudyDays++
		}
	}

	sessions, _ := s.catService.GetUserSessions(ctx, userID)
	var latestEstimateAt time.Time
	var latestEstimateSession *models.TestSession
	for _, session := range sessions {
		if session.CompletedAt == nil || session.CompletedAt.Before(weekStart) {
			continue
		}
		report.Sessions++
		if session.OverallScore != nil && *session.OverallScore > 0 {
			report.MockTests++
			if latestEstimateAt.IsZero() || session.CompletedAt.After(latestEstimateAt) {
				latestEstimateAt = *session.CompletedAt
				report.CurrentEstimate = *session.OverallScore
				sessionCopy := session
				latestEstimateSession = &sessionCopy
			}
		}
	}
	if report.CurrentEstimate > 0 {
		report.RangeLow = int(math.Max(10, float64(report.CurrentEstimate-10)))
		report.RangeHigh = int(math.Min(160, float64(report.CurrentEstimate+10)))
	}

	errorsList, _ := s.storage.Study().GetErrors(ctx, userID)
	for _, item := range errorsList {
		if item.CreatedAt.After(weekStart) {
			report.ErrorsAdded++
		}
		if item.Mastered && item.LastReviewedAt != nil && item.LastReviewedAt.After(weekStart) {
			report.ErrorsMastered++
		}
	}

	cards, _ := s.storage.Study().GetSRSCards(ctx, userID)
	for _, card := range cards {
		if !card.LastReviewedAt.IsZero() && card.LastReviewedAt.After(weekStart) {
			report.SRSReviews++
		}
	}

	if latestEstimateSession != nil {
		// Weakest skill from the most recent completed mock session.
		type skill struct {
			name  string
			value int
		}
		skills := []skill{
			{"Speaking", intVal(latestEstimateSession.SpeakingScore)},
			{"Writing", intVal(latestEstimateSession.WritingScore)},
			{"Reading", intVal(latestEstimateSession.ReadingScore)},
			{"Listening", intVal(latestEstimateSession.ListeningScore)},
		}
		lowest := 161
		for _, item := range skills {
			if item.value > 0 && item.value < lowest {
				lowest = item.value
				report.WeakestSkill = item.name
			}
		}
	}

	if report.WeakestSkill != "" {
		report.Recommendations = append(report.Recommendations,
			"Следующая неделя: 2 короткие сессии на "+report.WeakestSkill+" и один полный mock.")
	}
	if report.ErrorsAdded > report.ErrorsMastered {
		report.Recommendations = append(report.Recommendations,
			"В тетради ошибок больше новых записей, чем освоенных. Закройте 5 повторений в SRS.")
	}
	if report.StudyDays < 3 {
		report.Recommendations = append(report.Recommendations,
			"Регулярность важнее длины сессии: запланируйте 3 занятия по 15–20 минут.")
	}
	if len(report.Recommendations) == 0 {
		report.Recommendations = append(report.Recommendations,
			"Продолжайте текущий план и пройдите контрольный mock в конце недели.")
	}

	return report, nil
}

// coachTypes are the productive skills that have a coaching view.
var coachTypes = map[string]bool{
	"WRITE_PHOTO":          true,
	"INTERACTIVE_WRITING":  true,
	"WRITING_SAMPLE":       true,
	"SPEAK_PHOTO":          true,
	"READ_THEN_SPEAK":      true,
	"INTERACTIVE_SPEAKING": true,
	"SPEAKING_SAMPLE":      true,
}

// BuildCoachReport compares the speaking/writing answers of an attempt with
// the student's previous attempt at the same task type. Provider failures are
// reported as unavailable instead of being turned into a zero skill.
func (s *StudyService) BuildCoachReport(ctx context.Context, sessionID, userID string) (*models.CoachReport, error) {
	session, err := s.catService.GetSession(ctx, sessionID, userID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, errors.New("session not found")
	}

	evaluations, err := s.catService.GetSessionEvaluations(ctx, sessionID, userID)
	if err != nil {
		return nil, err
	}

	// Previous evaluations of the same task type from the student's prior
	// completed sessions, newest first.
	neededTypes := make(map[string]bool)
	for _, ev := range evaluations {
		if coachTypes[ev.QuestionType] {
			neededTypes[ev.QuestionType] = true
		}
	}
	previous := make(map[string]*models.EvaluationResult)
	if len(neededTypes) > 0 {
		if sessions, err := s.catService.GetUserSessions(ctx, userID); err == nil {
			sort.Slice(sessions, func(i, j int) bool {
				return timeVal(sessions[i].CompletedAt).After(timeVal(sessions[j].CompletedAt))
			})
			for _, other := range sessions {
				if other.ID == sessionID || other.CompletedAt == nil {
					continue
				}
				if session.CompletedAt != nil && !other.CompletedAt.Before(*session.CompletedAt) {
					continue
				}
				if session.CompletedAt == nil && other.CompletedAt.After(session.CreatedAt) {
					continue
				}
				items, evalErr := s.catService.GetSessionEvaluations(ctx, other.ID, userID)
				if evalErr != nil {
					continue
				}
				for index := range items {
					item := items[index]
					if !neededTypes[item.QuestionType] || item.Status != "COMPLETED" {
						continue
					}
					if _, exists := previous[item.QuestionType]; !exists {
						previous[item.QuestionType] = &item
					}
				}
				if len(previous) >= len(neededTypes) {
					break
				}
			}
		}
	}

	report := &models.CoachReport{SessionID: sessionID, Items: []models.CoachItem{}}
	failed := 0

	for _, evaluation := range evaluations {
		if !coachTypes[evaluation.QuestionType] {
			continue
		}
		if evaluation.Status != "COMPLETED" {
			failed++
			report.Items = append(report.Items, models.CoachItem{
				QuestionID:      evaluation.QuestionID,
				QuestionType:    evaluation.QuestionType,
				Status:          evaluation.Status,
				Provider:        evaluation.Provider,
				Improvements:    []string{},
				Evidence:        []models.CoachEvidence{},
				Recommendations: []string{},
				PracticeURL:     coachPracticeURL(evaluation.QuestionType),
			})
			continue
		}

		recommendations := evaluation.Recommendations
		if recommendations == nil {
			recommendations = []string{}
		}
		item := models.CoachItem{
			QuestionID:       evaluation.QuestionID,
			QuestionType:     evaluation.QuestionType,
			Status:           evaluation.Status,
			Score:            evaluation.Score,
			CEFRLevel:        evaluation.CEFRLevel,
			Provider:         evaluation.Provider,
			EvaluatorVersion: evaluation.EvaluatorVersion,
			Feedback:         evaluation.Feedback,
			TranscriptSource: evaluation.TranscriptSource,
			Improvements:     []string{},
			Evidence:         []models.CoachEvidence{},
			Recommendations:  recommendations,
			PracticeURL:      coachPracticeURL(evaluation.QuestionType),
		}
		for _, span := range evaluation.EvidenceSpans {
			item.Evidence = append(item.Evidence, models.CoachEvidence{
				Span: span.Text,
				Rule: span.Label,
				Fix:  span.Suggestion,
			})
		}

		if prior, ok := previous[evaluation.QuestionType]; ok {
			previousScore := prior.Score
			delta := evaluation.Score - prior.Score
			item.PreviousScore = &previousScore
			item.ScoreDelta = &delta
			if delta > 0.001 {
				item.Improvements = append(item.Improvements, fmt.Sprintf(
					"Оценка выросла на %.2f по сравнению с прошлой попыткой (%.2f → %.2f).",
					delta, prior.Score, evaluation.Score,
				))
			} else if delta < -0.001 {
				item.Improvements = append(item.Improvements, fmt.Sprintf(
					"Оценка снизилась на %.2f по сравнению с прошлой попыткой (%.2f → %.2f).",
					-delta, prior.Score, evaluation.Score,
				))
			} else {
				item.Improvements = append(item.Improvements, "Оценка не изменилась относительно прошлой попытки.")
			}
			if evaluation.CEFRLevel != "" && prior.CEFRLevel != "" && evaluation.CEFRLevel != prior.CEFRLevel {
				item.Improvements = append(item.Improvements, fmt.Sprintf(
					"Уровень CEFR: %s → %s.", prior.CEFRLevel, evaluation.CEFRLevel,
				))
			}
			if prior.UniqueWords > 0 {
				if diff := evaluation.UniqueWords - prior.UniqueWords; diff != 0 {
					item.Improvements = append(item.Improvements, fmt.Sprintf(
						"Уникальных слов: %+d (было %d, стало %d).", diff, prior.UniqueWords, evaluation.UniqueWords,
					))
				}
			}
		} else {
			item.Improvements = append(item.Improvements, "Это первая попытка по этому типу задания — сравнение появится после следующей.")
		}

		report.Items = append(report.Items, item)
	}

	report.Available = len(report.Items) > 0
	if !report.Available {
		report.Notice = "В этой попытке нет ответов Speaking или Writing."
	} else if failed == len(report.Items) {
		report.Notice = "Оценка недоступна: провайдер оценивания не ответил. Это не нулевой навык — попробуйте переоценить ответ позже."
	}

	return report, nil
}

// SaveCoachErrors turns the weakest coaching observations into repeatable
// Error Notebook entries. It is idempotent: identical active errors are not
// duplicated by SaveError.
func (s *StudyService) SaveCoachErrors(ctx context.Context, sessionID, userID string) (int, error) {
	report, err := s.BuildCoachReport(ctx, sessionID, userID)
	if err != nil {
		return 0, err
	}

	existingIDs := make(map[string]bool)
	if existing, listErr := s.storage.Study().GetErrors(ctx, userID); listErr == nil {
		for _, item := range existing {
			existingIDs[item.ID] = true
		}
	}

	created := 0
	for _, item := range report.Items {
		if item.Status != "COMPLETED" {
			continue
		}
		if len(item.Evidence) == 0 && len(item.Recommendations) == 0 {
			continue
		}

		prompt := fmt.Sprintf("%s: %s", item.QuestionType, coachTaskTitle(item.QuestionType))
		correct := ""
		explanation := ""
		if len(item.Evidence) > 0 {
			correct = item.Evidence[0].Fix
			explanation = fmt.Sprintf("Наблюдение: %s. Правило: %s.", item.Evidence[0].Span, item.Evidence[0].Rule)
		}
		if correct == "" && len(item.Recommendations) > 0 {
			correct = item.Recommendations[0]
		}
		if correct == "" {
			correct = item.Feedback
		}
		if strings.TrimSpace(correct) == "" {
			continue
		}

		saved, saveErr := s.SaveError(ctx, userID, models.SaveErrorRequest{
			QuestionType:  item.QuestionType,
			Prompt:        prompt,
			UserAnswer:    item.Feedback,
			CorrectAnswer: correct,
			Explanation:   explanation,
		})
		if saveErr != nil {
			continue
		}
		if saved != nil && !existingIDs[saved.ID] {
			existingIDs[saved.ID] = true
			created++
		}
	}

	return created, nil
}

func coachPracticeURL(questionType string) string {
	switch questionType {
	case "WRITE_PHOTO", "INTERACTIVE_WRITING", "WRITING_SAMPLE":
		return "/practice"
	case "SPEAK_PHOTO", "READ_THEN_SPEAK", "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE":
		return "/practice"
	default:
		return "/practice"
	}
}

func coachTaskTitle(questionType string) string {
	switch questionType {
	case "WRITE_PHOTO":
		return "Write about the photo"
	case "INTERACTIVE_WRITING":
		return "Interactive writing"
	case "WRITING_SAMPLE":
		return "Writing sample"
	case "SPEAK_PHOTO":
		return "Speak about the photo"
	case "READ_THEN_SPEAK":
		return "Read then speak"
	case "INTERACTIVE_SPEAKING":
		return "Interactive speaking"
	case "SPEAKING_SAMPLE":
		return "Speaking sample"
	default:
		return questionType
	}
}

// minInt returns the smaller of two integers.
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// fitTasksToBudget keeps only the tasks that fit into the time the student has
// available today. The highest-priority tasks win; if even the shortest task
// does not fit, the plan stays empty instead of pretending the time is enough.
func taskPriorityRank(priority string) int {
	switch strings.ToUpper(strings.TrimSpace(priority)) {
	case "HIGH":
		return 0
	case "MEDIUM":
		return 1
	default:
		return 2
	}
}

func fitTasksToBudget(tasks []models.DailyTask, budgetMinutes int) []models.DailyTask {
	if len(tasks) == 0 || budgetMinutes <= 0 {
		return tasks
	}
	ordered := make([]models.DailyTask, len(tasks))
	copy(ordered, tasks)
	sort.SliceStable(ordered, func(i, j int) bool {
		return taskPriorityRank(ordered[i].Priority) < taskPriorityRank(ordered[j].Priority)
	})
	kept := make([]models.DailyTask, 0, len(ordered))
	used := 0
	for _, task := range ordered {
		minutes := task.EstimatedMinutes
		if minutes <= 0 {
			minutes = 10
		}
		if used+minutes > budgetMinutes {
			continue
		}
		kept = append(kept, task)
		used += minutes
	}
	return kept
}

// CreatePracticeAssignment issues a clean, server-side practice assignment without revealing correct answers.
// ResolveQuestionType returns the canonical type stored for a question ID. It
// is used by handlers so a client cannot understate the type to avoid the
// speaking quota.
func (s *StudyService) ResolveQuestionType(ctx context.Context, questionType, questionID string) string {
	if questionID != "" && s.catService != nil {
		if question, err := s.catService.QuestionByID(ctx, questionID); err == nil && question != nil && question.Type != "" {
			return question.Type
		}
	}
	return questionType
}

func (s *StudyService) CreatePracticeAssignment(ctx context.Context, userID, questionType string, excludeQuestionIDs ...string) (*models.PracticeAssignment, error) {
	if questionType == "" {
		return nil, errors.New("questionType is required")
	}

	var result *models.PracticeAssignment
	err := s.storage.Sessions().WithUserLock(ctx, userID, func(ctx context.Context) error {
		if isSpeakingType(questionType) {
			if err := checkSpeakingDailyLimit(ctx, s.storage.Study(), userID); err != nil {
				return err
			}
		}

		questions, err := s.storage.Questions().ListByTypeAndDifficulty(ctx, questionType, "")
		if err != nil || len(questions) == 0 {
			return fmt.Errorf("no active questions found for type: %s", questionType)
		}

		selected := questions[0]
		if len(questions) > 1 {
			excludeSet := make(map[string]struct{}, len(excludeQuestionIDs)+25)
			for _, id := range excludeQuestionIDs {
				if trimmed := strings.TrimSpace(id); trimmed != "" {
					excludeSet[trimmed] = struct{}{}
				}
			}
			var recent []models.PracticeAttempt
			if userID != "" {
				recent, _ = s.storage.Study().GetPracticeAttempts(ctx, userID, questionType, 25)
				for _, att := range recent {
					if trimmed := strings.TrimSpace(att.QuestionID); trimmed != "" {
						excludeSet[trimmed] = struct{}{}
					}
				}
			}
			candidates := make([]models.Question, 0, len(questions))
			for _, q := range questions {
				if _, excluded := excludeSet[q.ID]; !excluded {
					candidates = append(candidates, q)
				}
			}
			if len(candidates) == 0 {
				immediateExclude := make(map[string]struct{}, len(excludeQuestionIDs)+1)
				for _, id := range excludeQuestionIDs {
					if trimmed := strings.TrimSpace(id); trimmed != "" {
						immediateExclude[trimmed] = struct{}{}
					}
				}
				if len(recent) > 0 && strings.TrimSpace(recent[0].QuestionID) != "" {
					immediateExclude[strings.TrimSpace(recent[0].QuestionID)] = struct{}{}
				}
				for _, q := range questions {
					if _, excluded := immediateExclude[q.ID]; !excluded {
						candidates = append(candidates, q)
					}
				}
			}
			if len(candidates) == 0 {
				candidates = questions
			}
			idx := 0
			if len(candidates) > 1 {
				if n, randErr := rand.Int(rand.Reader, big.NewInt(int64(len(candidates)))); randErr == nil {
					idx = int(n.Int64())
				}
			}
			selected = candidates[idx]
		}

		sanitizedPayload := sanitizeContentPayload(selected.Type, selected.ContentPayload)
		asgn := &models.PracticeAssignment{
			AssignmentID:   "asgn-" + uuid.NewString()[:12],
			UserID:         userID,
			QuestionID:     selected.ID,
			QuestionType:   selected.Type,
			DifficultyBand: selected.DifficultyBand,
			ContentPayload: sanitizedPayload,
			CorrectAnswers: selected.CorrectAnswers,
			TimeLimitSec:   selected.TimeLimitSec,
			CreatedAt:      time.Now().UTC(),
		}

		if err := s.storage.Study().CreatePracticeAssignment(ctx, asgn); err != nil {
			return fmt.Errorf("failed to create practice assignment: %w", err)
		}
		result = asgn
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetPracticeAssignment returns a previously issued practice assignment.
func (s *StudyService) GetPracticeAssignment(ctx context.Context, userID, assignmentID string) (*models.PracticeAssignment, error) {
	if assignmentID == "" {
		return nil, errors.New("assignmentId is required")
	}
	if userID == "" {
		return nil, errors.New("authorization required")
	}
	return s.storage.Study().GetPracticeAssignment(ctx, userID, assignmentID)
}

// RecordPracticeAttempt grades a drill on the server when a question ID is
// supplied. Client-reported isCorrect/score are ignored.
func (s *StudyService) RecordPracticeAttempt(ctx context.Context, userID, assignmentID string, userResponse json.RawMessage, timeSpentSec int) (*models.PracticeAttempt, error) {
	if assignmentID == "" {
		return nil, errors.New("assignmentId is required for server-graded practice")
	}

	var attempt *models.PracticeAttempt
	err := s.storage.Sessions().WithUserLock(ctx, userID, func(ctx context.Context) error {
		asgn, err := s.GetPracticeAssignment(ctx, userID, assignmentID)
		if err != nil {
			return err
		}
		if isSpeakingType(asgn.QuestionType) {
			if err := checkSpeakingDailyLimit(ctx, s.storage.Study(), userID); err != nil {
				return err
			}
		}

		// Grade only against the immutable snapshot captured when the assignment
		// was issued. A later edit to the question bank cannot change the answer.
		snapshot := &models.Question{
			ID:             asgn.QuestionID,
			Type:           asgn.QuestionType,
			ContentPayload: asgn.ContentPayload,
			CorrectAnswers: asgn.CorrectAnswers,
		}
		isCorrect := false
		score := 0.0
		serverGraded := false
		if closedCorrect, closedScore, handled := GradeClosedItem(snapshot, userResponse); handled {
			isCorrect, score, serverGraded = closedCorrect, closedScore, true
		} else if isOpenEndedQuestionType(snapshot.Type) {
			userText, transcript, _, durationSec := extractUserText(userResponse)
			var evaluation models.EvaluationResult
			if isSpeakingType(snapshot.Type) {
				spokenText := transcript
				if spokenText == "" {
					spokenText = userText
				}
				evaluation = NewEvaluator().EvaluateSpeaking("", asgn.QuestionID, snapshot.Type, spokenText, durationSec, extractContextKeywords(snapshot.ContentPayload))
			} else {
				writtenText := userText
				if writtenText == "" {
					writtenText = transcript
				}
				evaluation = NewEvaluator().EvaluateWriting("", asgn.QuestionID, snapshot.Type, writtenText, extractContextKeywords(snapshot.ContentPayload))
			}
			score = evaluation.Score
			isCorrect = evaluation.Score >= 0.6
			serverGraded = true
		}

		promptText := questionPromptText(asgn.QuestionType, asgn.ContentPayload, asgn.QuestionID)
		attempt = &models.PracticeAttempt{
			ID:            uuid.NewString(),
			UserID:        userID,
			AssignmentID:  assignmentID,
			QuestionType:  asgn.QuestionType,
			QuestionID:    asgn.QuestionID,
			PromptContext: promptText,
			UserResponse:  userResponse,
			IsCorrect:     isCorrect,
			Score:         score,
			TimeSpentSec:  timeSpentSec,
			CreatedAt:     time.Now().UTC(),
		}
		if err := s.storage.Study().SubmitPracticeAssignment(ctx, userID, assignmentID, attempt); err != nil {
			return err
		}
		attempt.CorrectAnswers = asgn.CorrectAnswers
		attempt.CorrectAnswer = humanizeAnswer(asgn.QuestionType, asgn.CorrectAnswers)

		today := time.Now().UTC().Format("2006-01-02")
		_ = s.storage.Study().RecordActivity(ctx, userID, today, "practice")
		_ = s.CompletePlanTaskWithSource(ctx, userID, "task-drill", today, "practice_attempt")
		if serverGraded {
			skill := MapQuestionTypeToSkill(asgn.QuestionType)
			_ = s.storage.Study().UpdateSkillMastery(ctx, userID, skill, score)
			if isCorrect {
				if s.dailyXPAllowed(ctx, userID, "practice", 150) {
					_, _ = s.AwardXP(ctx, userID, "practice", "practice:"+attempt.ID, 15)
				}
			} else {
				correctText := humanizeAnswer(asgn.QuestionType, asgn.CorrectAnswers)
				if correctText == "" {
					correctText = "Check correct solution"
				}
				_, _ = s.SaveError(ctx, userID, models.SaveErrorRequest{
					QuestionID:    asgn.QuestionID,
					QuestionType:  asgn.QuestionType,
					Skill:         skill,
					Prompt:        promptText,
					UserAnswer:    humanizeAnswer(asgn.QuestionType, userResponse),
					CorrectAnswer: correctText,
					Explanation:   "Practice drill error",
				})
			}
		}
		emitLearningEvent(ctx, s.storage.Study(), userID, "practice_submitted", "practice:"+attempt.ID, map[string]any{
			"questionType": asgn.QuestionType,
			"questionId":   asgn.QuestionID,
			"assignmentId": assignmentID,
			"score":        score,
			"isCorrect":    isCorrect,
			"serverGraded": serverGraded,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return attempt, nil
}

// humanizeAnswer turns the server's structured answer key into something a
// learner can type and compare in the error notebook.
func humanizeAnswer(questionType string, raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return ""
	}
	var generic map[string]interface{}
	if err := json.Unmarshal(raw, &generic); err == nil {
		if questionType == "READ_SELECT" {
			if value, ok := generic["isReal"].(bool); ok {
				if value {
					return "yes"
				}
				return "no"
			}
			if value, ok := generic["selected"].(bool); ok {
				if value {
					return "yes"
				}
				return "no"
			}
		}
		for _, key := range []string{"fullWord", "sentence", "expectedSentence", "text", "word", "answer", "missingLetters", "gapCorrect"} {
			if value, ok := generic[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		for _, key := range []string{"answers", "turnsAnswers"} {
			if answers, ok := generic[key].([]interface{}); ok && len(answers) > 0 {
				parts := make([]string, 0, len(answers))
				for _, item := range answers {
					switch typed := item.(type) {
					case string:
						if strings.TrimSpace(typed) != "" {
							parts = append(parts, strings.TrimSpace(typed))
						}
					case float64:
						parts = append(parts, fmt.Sprintf("%g", typed))
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, ", ")
				}
			}
		}
	}
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return strings.TrimSpace(plain)
	}
	return strings.Trim(trimmed, "\\\"")
}

func normalizeRecallAnswer(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	normalized = strings.NewReplacer(".", "", ",", "", "!", "", "?", "", ";", "", ":", "", "\"", "", "'", "").Replace(normalized)
	return strings.Join(strings.Fields(normalized), " ")
}

// RecordTypingAttempt saves a student typing trainer test and updates best WPM.
func (s *StudyService) RecordTypingAttempt(ctx context.Context, userID string, wpm int, accuracy float64, mode string, durationSec int) (*models.TypingAttempt, error) {
	if wpm < 0 || wpm > 250 {
		return nil, errors.New("invalid wpm value")
	}
	if accuracy < 0 || accuracy > 100 {
		return nil, errors.New("invalid accuracy value")
	}
	if durationSec <= 0 {
		durationSec = 30
	}
	if mode == "" {
		mode = "time"
	}

	attemptID := uuid.NewString()
	attempt := &models.TypingAttempt{
		ID:          attemptID,
		UserID:      userID,
		WPM:         wpm,
		Accuracy:    accuracy,
		Mode:        mode,
		DurationSec: durationSec,
		CreatedAt:   time.Now().UTC(),
	}

	if err := s.storage.Study().RecordTypingAttempt(ctx, attempt); err != nil {
		return nil, fmt.Errorf("failed to record typing attempt: %w", err)
	}

	today := time.Now().UTC().Format("2006-01-02")
	_ = s.storage.Study().RecordActivity(ctx, userID, today, "typing")

	// Award XP for typing: 10 XP if duration >= 15s, accuracy >= 70%, WPM >= 20, within 50 XP/day cap
	if durationSec >= 15 && accuracy >= 70.0 && wpm >= 20 {
		_ = s.storage.Users().WithUserLock(ctx, userID, func(ctx context.Context) error {
			if s.dailyXPAllowed(ctx, userID, "typing", 50) {
				_, _ = s.AwardXP(ctx, userID, "typing", "typing:"+attemptID, 10)
			}
			return nil
		})
	}
	emitLearningEvent(ctx, s.storage.Study(), userID, "typing_submitted", "typing:"+attemptID, map[string]any{
		"wpm":      wpm,
		"accuracy": accuracy,
	})

	return attempt, nil
}

func (s *StudyService) GetTypingHistory(ctx context.Context, userID string) (int, []models.TypingAttempt, error) {
	bestWPM, err := s.storage.Study().GetBestTypingWPM(ctx, userID)
	if err != nil {
		return 0, nil, err
	}
	attempts, err := s.storage.Study().GetTypingAttempts(ctx, userID, 20)
	if err != nil {
		return 0, nil, err
	}
	return bestWPM, attempts, nil
}

func (s *StudyService) GetSkillMastery(ctx context.Context, userID string) (map[string]models.UserSkillMastery, error) {
	return s.storage.Study().GetSkillMastery(ctx, userID)
}

// DeduceErrorCategory classifies the error based on question type and explanation keywords.
func DeduceErrorCategory(questionType, explanation string) string {
	lowerExp := strings.ToLower(explanation)
	switch {
	case strings.Contains(lowerExp, "connector") || strings.Contains(lowerExp, "linking") || strings.Contains(lowerExp, "however") || strings.Contains(lowerExp, "therefore"):
		return "connector"
	case strings.Contains(lowerExp, "collocation") || strings.Contains(lowerExp, "preposition") || strings.Contains(lowerExp, "phrase"):
		return "collocation"
	case strings.Contains(lowerExp, "subject") || strings.Contains(lowerExp, "verb") || strings.Contains(lowerExp, "agreement") || strings.Contains(lowerExp, "plural") || strings.Contains(lowerExp, "tense"):
		return "grammar"
	case questionType == "FILL_BLANKS" || questionType == "C_TEST" || strings.Contains(lowerExp, "morpheme") || strings.Contains(lowerExp, "prefix") || strings.Contains(lowerExp, "suffix"):
		return "morpheme"
	case questionType == "READ_SELECT" || questionType == "LISTEN_SELECT":
		return "vocabulary"
	default:
		return "general"
	}
}

// DeduceErrorRule provides an academic rule hint based on category and explanation.
func DeduceErrorRule(category, explanation string) string {
	switch category {
	case "morpheme":
		return "Word Formation: Check grammatical part of speech and affix spelling."
	case "connector":
		return "Discourse Markers: Select cohesive devices reflecting contrasting or causal relations."
	case "collocation":
		return "Academic Collocations: Pair words following standard academic English usage."
	case "grammar":
		return "Subject-Verb Concord: Ensure agreement in number, person, and tense continuity."
	case "vocabulary":
		return "Lexical Authenticity: Differentiate genuine C1/C2 terms from pseudo-words."
	default:
		if explanation != "" {
			return explanation
		}
		return "General Accuracy: Review context and verify intended meaning."
	}
}

// GenerateContextVariants creates alternate practice sentences for deep retention.
func maskTransferToken(answer string) string {
	runes := []rune(strings.TrimSpace(answer))
	if len(runes) <= 2 {
		return strings.Repeat("_", len(runes))
	}
	prefixLen := 1
	if len(runes) >= 6 {
		prefixLen = 2
	}
	return string(runes[:prefixLen]) + strings.Repeat("_", len(runes)-prefixLen)
}

func GenerateContextVariants(category, prompt, correctAnswer, rule string) []models.ContextVariant {
	var variants []models.ContextVariant
	cleanAns := strings.TrimSpace(correctAnswer)
	if cleanAns == "" {
		return variants
	}
	masked := maskTransferToken(cleanAns)

	switch category {
	case "connector":
		variants = append(variants, models.ContextVariant{
			Prompt:        fmt.Sprintf("The research hypotheses were rigorous; %s, empirical validation required additional trials.", masked),
			CorrectAnswer: cleanAns,
			Explanation:   "Подберите логический связующий переход (без подсказки ответа).",
		})
		variants = append(variants, models.ContextVariant{
			Prompt:        fmt.Sprintf("Initial simulations failed to reproduce expected outcomes; %s, the engineers refined the parameters.", masked),
			CorrectAnswer: cleanAns,
			Explanation:   "Свяжите два независимых научных утверждения.",
		})
	case "collocation":
		variants = append(variants, models.ContextVariant{
			Prompt:        fmt.Sprintf("Scholars emphasize that evidence must %s claims in peer-reviewed policy debates (%s).", masked, rule),
			CorrectAnswer: cleanAns,
			Explanation:   "Закрепите академическую коллокацию в новом контексте.",
		})
	case "morpheme":
		variants = append(variants, models.ContextVariant{
			Prompt:        fmt.Sprintf("The committee reviewed a %s proposal designed to unify regional standards.", masked),
			CorrectAnswer: cleanAns,
			Explanation:   "Обратите внимание на корректную морфологическую форму и суффикс.",
		})
	default:
		hintNote := rule
		if hintNote == "" {
			hintNote = fmt.Sprintf("длина: %d симв.", len([]rune(cleanAns)))
		}
		variants = append(variants, models.ContextVariant{
			Prompt:        fmt.Sprintf("Перенос в новый контекст: вставьте подходящее выражение (%s) — %s.", masked, hintNote),
			CorrectAnswer: cleanAns,
			Explanation:   hintNote,
		})
	}

	return variants
}
