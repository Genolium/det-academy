package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"det-academy-backend/internal/handlers"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func TestWave1CStudyPlanListeningBranchAndBudget(t *testing.T) {
	store := memory.New()
	theory := service.NewTheoryService(store.Theory())
	cat := service.NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := service.NewStudyService(store, theory, cat)
	ctx := context.Background()

	userID := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: userID, Email: "plan-" + userID[:8] + "@example.com",
		PasswordHash: "hash", Name: "Planner", Role: "student", Locale: "ru",
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	now := time.Now().UTC()
	overall, speaking, writing, reading, listening := 115, 125, 120, 120, 85
	sess := &models.TestSession{
		ID: uuid.NewString(), UserID: userID, CandidateName: "Planner",
		Status: "COMPLETED", Mode: "full",
		OverallScore: &overall, SpeakingScore: &speaking, WritingScore: &writing,
		ReadingScore: &reading, ListeningScore: &listening,
		CompletedAt: &now, CreatedAt: now,
	}
	if err := store.Sessions().Create(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if _, err := study.UpdateGoals(ctx, userID, models.UpdateGoalsRequest{
		TargetScore:  130,
		TargetDate:   now.AddDate(0, 0, 14).Format("2006-01-02"),
		DailyMinutes: 20,
	}); err != nil {
		t.Fatalf("update goal: %v", err)
	}

	plan, err := study.GetStudyPlan(ctx, userID)
	if err != nil {
		t.Fatalf("GetStudyPlan: %v", err)
	}
	var drillFound bool
	for _, task := range plan.TasksToday {
		if task.ID == "task-drill" && strings.Contains(task.Title, "Listening") {
			drillFound = true
		}
	}
	if !drillFound {
		t.Fatalf("expected Listening task-drill in study plan, got %+v", plan.TasksToday)
	}
}

func TestWave1CWeeklyReportUTCDaysAndNewestEstimate(t *testing.T) {
	store := memory.New()
	theory := service.NewTheoryService(store.Theory())
	cat := service.NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := service.NewStudyService(store, theory, cat)
	ctx := context.Background()

	userID := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: userID, Email: "weekly-" + userID[:8] + "@example.com",
		PasswordHash: "hash", Name: "Weekly", Role: "student", Locale: "ru",
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	now := time.Now().UTC()
	sixDaysAgo := now.Truncate(24*time.Hour).AddDate(0, 0, -6).Format("2006-01-02")
	today := now.Format("2006-01-02")
	_ = store.Study().RecordActivity(ctx, userID, sixDaysAgo, "practice")
	_ = store.Study().RecordActivity(ctx, userID, today, "practice")

	oldScore, newScore := 95, 135
	oldTime := now.Add(-72 * time.Hour)
	newTime := now.Add(-12 * time.Hour)
	// Insert newest first, older second to mirror GetUserSessions DESC ordering.
	_ = store.Sessions().Create(ctx, &models.TestSession{
		ID: uuid.NewString(), UserID: userID, Status: "COMPLETED", Mode: "full",
		OverallScore: &newScore, ReadingScore: &newScore, ListeningScore: &newScore,
		SpeakingScore: &newScore, WritingScore: &newScore,
		CompletedAt: &newTime, CreatedAt: newTime,
	})
	_ = store.Sessions().Create(ctx, &models.TestSession{
		ID: uuid.NewString(), UserID: userID, Status: "COMPLETED", Mode: "full",
		OverallScore: &oldScore, ReadingScore: &oldScore, ListeningScore: &oldScore,
		SpeakingScore: &oldScore, WritingScore: &oldScore,
		CompletedAt: &oldTime, CreatedAt: oldTime,
	})

	report, err := study.GetWeeklyReport(ctx, userID)
	if err != nil {
		t.Fatalf("GetWeeklyReport: %v", err)
	}
	if report.StudyDays != 2 {
		t.Fatalf("StudyDays = %d, want 2 (must include exact UTC 6-days-ago boundary)", report.StudyDays)
	}
	if report.CurrentEstimate != 135 {
		t.Fatalf("CurrentEstimate = %d, want 135 (must keep newest session estimate)", report.CurrentEstimate)
	}
}

func TestWave1CCoachReportIgnoresFutureSessionsAndDedupCount(t *testing.T) {
	store, study, userID := coachFixture(t)
	ctx := context.Background()

	t1 := time.Now().UTC().Add(-48 * time.Hour)
	t2 := time.Now().UTC().Add(-24 * time.Hour)
	s1 := coachSession(t, store, userID, t1)
	s2 := coachSession(t, store, userID, t2)
	coachEvaluation(t, store, s1.ID, "WRITE_PHOTO", "COMPLETED", 0.55)
	coachEvaluation(t, store, s2.ID, "WRITE_PHOTO", "COMPLETED", 0.85)

	reportS1, err := study.BuildCoachReport(ctx, s1.ID, userID)
	if err != nil {
		t.Fatalf("BuildCoachReport s1: %v", err)
	}
	if len(reportS1.Items) != 1 || reportS1.Items[0].ScoreDelta != nil {
		t.Fatalf("earlier session must ignore future session comparison, got %+v", reportS1.Items)
	}

	firstCreated, err := study.SaveCoachErrors(ctx, s2.ID, userID)
	if err != nil || firstCreated != 1 {
		t.Fatalf("first SaveCoachErrors = (%d, %v), want (1, nil)", firstCreated, err)
	}
	secondCreated, err := study.SaveCoachErrors(ctx, s2.ID, userID)
	if err != nil || secondCreated != 0 {
		t.Fatalf("second SaveCoachErrors = (%d, %v), want (0, nil)", secondCreated, err)
	}
}

func TestWave1CPracticeXPRulesTypingGateAndAssignmentTTL(t *testing.T) {
	store := memory.New()
	theory := service.NewTheoryService(store.Theory())
	cat := service.NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := service.NewStudyService(store, theory, cat)
	ctx := context.Background()

	userID := uuid.NewString()
	_ = store.Users().Create(ctx, &models.User{
		ID: userID, Email: "xpcap-" + userID[:8] + "@example.com",
		PasswordHash: "hash", Name: "XPCap", Role: "student", Locale: "ru",
	})

	// Wrong practice attempt must award 0 XP.
	asgnWrong, err := study.CreatePracticeAssignment(ctx, userID, "READ_SELECT")
	if err != nil {
		t.Fatalf("create assignment: %v", err)
	}
	var ans struct {
		IsReal bool `json:"isReal"`
	}
	_ = json.Unmarshal(asgnWrong.CorrectAnswers, &ans)
	wrongPayload := []byte(`{"isReal":false}`)
	if !ans.IsReal {
		wrongPayload = []byte(`{"isReal":true}`)
	}
	if _, err := study.RecordPracticeAttempt(ctx, userID, asgnWrong.AssignmentID, wrongPayload, 5); err != nil {
		t.Fatalf("wrong practice attempt: %v", err)
	}
	if total, _ := store.Study().XPTotal(ctx, userID); total != 0 {
		t.Fatalf("wrong practice answer awarded %d XP, want 0", total)
	}

	// Short typing (< 15s) awards 0 XP; valid typing capped at 50 XP/day.
	if _, err := study.RecordTypingAttempt(ctx, userID, 60, 95, "time", 5); err != nil {
		t.Fatalf("short typing: %v", err)
	}
	if total, _ := store.Study().XPTotal(ctx, userID); total != 0 {
		t.Fatalf("sub-15s typing awarded %d XP, want 0", total)
	}
	for i := 0; i < 7; i++ {
		if _, err := study.RecordTypingAttempt(ctx, userID, 60, 95, "time", 30); err != nil {
			t.Fatalf("typing %d: %v", i, err)
		}
	}
	if total, _ := store.Study().XPTotal(ctx, userID); total != 50 {
		t.Fatalf("typing XP after 7 valid runs = %d, want daily cap 50", total)
	}

	// Practice daily cap = 150 XP -> total becomes 50 + 150 = 200 after 12 correct runs.
	for i := 0; i < 12; i++ {
		asgn, err := study.CreatePracticeAssignment(ctx, userID, "READ_SELECT")
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		if _, err := study.RecordPracticeAttempt(ctx, userID, asgn.AssignmentID, asgn.CorrectAnswers, 5); err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
	}
	if total, _ := store.Study().XPTotal(ctx, userID); total != 200 {
		t.Fatalf("total XP after 12 correct practice + typing cap = %d, want 200 (150 practice + 50 typing)", total)
	}

	// 24h TTL expiration check on PracticeAssignment.
	expiredAsgn := &models.PracticeAssignment{
		AssignmentID:   uuid.NewString(),
		UserID:         userID,
		QuestionID:     asgnWrong.QuestionID,
		QuestionType:   "READ_SELECT",
		DifficultyBand: "B1",
		ContentPayload: asgnWrong.ContentPayload,
		CorrectAnswers: asgnWrong.CorrectAnswers,
		TimeLimitSec:   15,
		CreatedAt:      time.Now().UTC().Add(-25 * time.Hour),
	}
	if err := store.Study().CreatePracticeAssignment(ctx, expiredAsgn); err != nil {
		t.Fatalf("store expired assignment: %v", err)
	}
	if _, err := study.GetPracticeAssignment(ctx, userID, expiredAsgn.AssignmentID); !errors.Is(err, repository.ErrPracticeAssignmentUnavailable) {
		t.Fatalf("expected ErrPracticeAssignmentUnavailable for 25h-old assignment, got %v", err)
	}
}

func TestWave1CSpeakingRubricEmptyZero(t *testing.T) {
	res := &models.EvaluationResult{
		Status: "EMPTY",
		Score:  0,
	}
	service.BuildSpeakingRubric(res, "")
	for _, criterion := range res.Rubric {
		if criterion.Score != 0 {
			t.Fatalf("expected zero rubric score for EMPTY speech, got %+v", criterion)
		}
	}
}

func TestWave1CArenaStripsBlanksAndGradesServerSide(t *testing.T) {
	store := memory.New()
	authService := service.NewAuthService(store.Users(), "arena-wave1c-secret", store.OAuthTransactions())
	u1 := &models.User{ID: uuid.NewString(), Email: "a1@example.com", Name: "Alpha", PasswordHash: "x", Role: "student"}
	u2 := &models.User{ID: uuid.NewString(), Email: "a2@example.com", Name: "Beta", PasswordHash: "x", Role: "student"}
	_ = store.Users().Create(context.Background(), u1)
	_ = store.Users().Create(context.Background(), u2)
	tok1, _ := authService.GenerateToken(u1)
	tok2, _ := authService.GenerateToken(u2)

	hub := handlers.NewArenaHub()
	go hub.Run()
	arenaHandler := handlers.NewArenaHandler(hub, store.Users(), store.Sessions())

	r := chi.NewRouter()
	r.Use(handlers.MetricsMiddleware)
	r.With(handlers.AuthMiddleware(authService)).Get("/arena/ws", arenaHandler.HandleWebSocket)
	server := httptest.NewServer(r)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/arena/ws"

	t.Setenv("ALLOWED_ORIGIN", "http://localhost:3000")
	dial := func(tok string) *websocket.Conn {
		h := http.Header{}
		h.Set("Authorization", "Bearer "+tok)
		h.Set("Origin", "http://localhost:3000")
		c, _, err := websocket.DefaultDialer.Dial(wsURL, h)
		if err != nil {
			t.Fatalf("dial ws: %v", err)
		}
		return c
	}

	c1 := dial(tok1)
	defer c1.Close()
	c2 := dial(tok2)
	defer c2.Close()

	joinMsg, _ := json.Marshal(map[string]any{"type": "join_queue", "payload": map[string]any{"playerElo": 1200}})
	_ = c1.WriteMessage(websocket.TextMessage, joinMsg)
	_ = c1.WriteMessage(websocket.TextMessage, joinMsg) // duplicate join must not self-match!
	_ = c2.WriteMessage(websocket.TextMessage, joinMsg)

	type matchMsg struct {
		Type    string `json:"type"`
		Payload struct {
			Challenge map[string]any `json:"challenge"`
		} `json:"payload"`
	}
	var m1, m2 matchMsg
	_ = c1.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw1, err := c1.ReadMessage()
	if err != nil {
		t.Fatalf("read match1: %v", err)
	}
	_ = c2.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw2, err := c2.ReadMessage()
	if err != nil {
		t.Fatalf("read match2: %v", err)
	}
	_ = json.Unmarshal(raw1, &m1)
	_ = json.Unmarshal(raw2, &m2)

	if m1.Type != "match_found" || m2.Type != "match_found" {
		t.Fatalf("expected match_found for both players, got %s and %s", m1.Type, m2.Type)
	}
	if _, leaked := m1.Payload.Challenge["blanks"]; leaked {
		t.Fatal("SECURITY: match_found leaked challenge answer key 'blanks' to client")
	}

	title, _ := m1.Payload.Challenge["title"].(string)
	var correctBlanks []string
	for _, ch := range handlers.ArenaChallenges {
		if ch.Title == title {
			correctBlanks = ch.Blanks
			break
		}
	}
	if len(correctBlanks) == 0 {
		t.Fatalf("could not match challenge title %q", title)
	}

	// Player 1 tries to spoof 100% accuracy and 0.01s time with wrong answers; Player 2 submits real answers.
	spoofFinish, _ := json.Marshal(map[string]any{
		"type": "player_finished",
		"payload": map[string]any{
			"timeTakenSec": 0.01,
			"accuracy":     1.0,
			"wordsCorrect": 99,
			"answers":      []string{"wrong"},
		},
	})
	realFinish, _ := json.Marshal(map[string]any{
		"type": "player_finished",
		"payload": map[string]any{
			"answers": correctBlanks,
		},
	})
	_ = c1.WriteMessage(websocket.TextMessage, spoofFinish)
	_ = c2.WriteMessage(websocket.TextMessage, realFinish)

	var r1, r2 struct {
		Type    string `json:"type"`
		Payload struct {
			Won      bool    `json:"won"`
			YourTime float64 `json:"yourTime"`
		} `json:"payload"`
	}
	_ = c1.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, resRaw1, err := c1.ReadMessage()
	if err != nil {
		t.Fatalf("read result1: %v", err)
	}
	_ = c2.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, resRaw2, err := c2.ReadMessage()
	if err != nil {
		t.Fatalf("read result2: %v", err)
	}
	_ = json.Unmarshal(resRaw1, &r1)
	_ = json.Unmarshal(resRaw2, &r2)

	if r1.Payload.Won || !r2.Payload.Won {
		t.Fatalf("expected honest Player 2 to win over spoofed Player 1: r1=%+v r2=%+v", r1.Payload, r2.Payload)
	}
	if r1.Payload.YourTime < 0.5 {
		t.Fatalf("expected server-computed elapsed time >= 0.5s, got %f", r1.Payload.YourTime)
	}
}
