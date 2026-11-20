package service

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDeduceErrorCategory(t *testing.T) {
	tests := []struct {
		name         string
		questionType string
		explanation  string
		expectedCat  string
	}{
		{
			name:         "Connector detection from explanation",
			questionType: "FILL_BLANKS",
			explanation:  "Use a contrasting however connector to join the sentences",
			expectedCat:  "connector",
		},
		{
			name:         "Collocation detection",
			questionType: "FILL_BLANKS",
			explanation:  "Look up academic collocation and preposition usage",
			expectedCat:  "collocation",
		},
		{
			name:         "Grammar concord detection",
			questionType: "WRITING",
			explanation:  "Subject and verb agreement error in third person plural",
			expectedCat:  "grammar",
		},
		{
			name:         "Morpheme detection by question type C_TEST",
			questionType: "C_TEST",
			explanation:  "Incomplete stem in academic paragraph",
			expectedCat:  "morpheme",
		},
		{
			name:         "Vocabulary detection by READ_SELECT",
			questionType: "READ_SELECT",
			explanation:  "Determine real English words from invented ones",
			expectedCat:  "vocabulary",
		},
		{
			name:         "Default general error",
			questionType: "SPEAKING",
			explanation:  "Clarify ideas and provide more details",
			expectedCat:  "general",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cat := DeduceErrorCategory(tt.questionType, tt.explanation)
			if cat != tt.expectedCat {
				t.Fatalf("expected category %s, got %s", tt.expectedCat, cat)
			}
		})
	}
}

func TestDeduceErrorRule(t *testing.T) {
	ruleConn := DeduceErrorRule("connector", "")
	if !strings.Contains(ruleConn, "Discourse Markers") {
		t.Errorf("expected discourse markers rule for connector, got %s", ruleConn)
	}

	ruleMorph := DeduceErrorRule("morpheme", "")
	if !strings.Contains(ruleMorph, "Word Formation") {
		t.Errorf("expected word formation rule for morpheme, got %s", ruleMorph)
	}

	ruleGrammar := DeduceErrorRule("grammar", "")
	if !strings.Contains(ruleGrammar, "Subject-Verb") {
		t.Errorf("expected subject-verb rule for grammar, got %s", ruleGrammar)
	}
}

func TestGenerateContextVariants(t *testing.T) {
	variants := GenerateContextVariants("connector", "Initial prompt", "moreover", "Discourse Markers")
	if len(variants) < 2 {
		t.Fatalf("expected at least 2 context variants for connector, got %d", len(variants))
	}
	for _, v := range variants {
		if v.CorrectAnswer != "moreover" {
			t.Errorf("expected correct answer moreover, got %s", v.CorrectAnswer)
		}
		if strings.Contains(strings.ToLower(v.Prompt), "moreover") || !strings.Contains(v.Prompt, "mo______") {
			t.Errorf("expected masked target (mo______) without leaking plaintext answer, got %s", v.Prompt)
		}
	}

	emptyVars := GenerateContextVariants("morpheme", "Prompt", "", "Rule")
	if len(emptyVars) != 0 {
		t.Errorf("expected 0 variants for empty answer, got %d", len(emptyVars))
	}
}

func TestSaveErrorWithAutomaticDeduction(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := NewStudyService(store, theory, cat)
	ctx := context.Background()

	item, err := study.SaveError(ctx, "user-123", models.SaveErrorRequest{
		QuestionType:  "FILL_BLANKS",
		Prompt:        "Economic growth was stalled; _______, the new policy failed.",
		UserAnswer:    "because",
		CorrectAnswer: "consequently",
		Explanation:   "Choose the right connector expressing cause and consequence.",
	})
	if err != nil {
		t.Fatalf("failed to save error: %v", err)
	}

	if item.ErrorCategory != "connector" {
		t.Errorf("expected deduced category 'connector', got %s", item.ErrorCategory)
	}
	if !strings.Contains(item.ErrorRule, "Discourse Markers") {
		t.Errorf("expected Discourse Markers in rule, got %s", item.ErrorRule)
	}
	if len(item.ContextVariants) < 2 {
		t.Errorf("expected at least 2 context variants, got %d", len(item.ContextVariants))
	}

	// Verify retrieval
	errorsList, err := study.GetErrors(ctx, "user-123")
	if err != nil {
		t.Fatalf("failed to get errors: %v", err)
	}
	if len(errorsList) != 1 {
		t.Fatalf("expected 1 error item, got %d", len(errorsList))
	}
	if errorsList[0].ErrorCategory != "connector" {
		t.Errorf("persisted error category mismatch: %s", errorsList[0].ErrorCategory)
	}
}

func TestVersionedSessionAndQuestionSnapshots(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	ctx := context.Background()

	session, _, err := cat.StartSession(ctx, "snap-user", "Snapshot User", "B1")
	if err != nil {
		t.Fatalf("failed to start session: %v", err)
	}

	if session.BlueprintVersion == "" {
		t.Errorf("expected non-empty BlueprintVersion in session")
	}
	if session.ScoringVersion == "" {
		t.Errorf("expected non-empty ScoringVersion in session")
	}

	// Fetch assigned questions
	assigned, err := store.Sessions().GetAssignedQuestions(ctx, session.ID, session.StageName)
	if err != nil {
		t.Fatalf("failed to get assigned questions: %v", err)
	}
	if len(assigned) > 0 {
		for _, aq := range assigned {
			if len(aq.QuestionSnapshot) == 0 {
				t.Errorf("expected non-empty QuestionSnapshot for question %s", aq.QuestionID)
			}
		}
	}

	// Complete the session and verify content snapshot
	session.Status = "COMPLETED"
	now := time.Now().UTC()
	session.CompletedAt = &now
	score := 125
	session.OverallScore = &score

	if err := store.Sessions().Update(ctx, session); err != nil {
		t.Fatalf("failed to update session: %v", err)
	}

	retrieved, err := store.Sessions().GetByID(ctx, session.ID)
	if err != nil {
		t.Fatalf("failed to get session: %v", err)
	}
	if retrieved.BlueprintVersion != session.BlueprintVersion {
		t.Errorf("blueprint version mismatch: got %s, want %s", retrieved.BlueprintVersion, session.BlueprintVersion)
	}
	if retrieved.ScoringVersion != session.ScoringVersion {
		t.Errorf("scoring version mismatch: got %s, want %s", retrieved.ScoringVersion, session.ScoringVersion)
	}
}

func TestPracticeAssignmentAndServerAuthoritativeGrading(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := NewStudyService(store, theory, cat)
	ctx := context.Background()

	// 1. Issue Practice Assignment for READ_SELECT
	asgn, err := study.CreatePracticeAssignment(ctx, "user-pr-1", "READ_SELECT")
	if err != nil {
		t.Fatalf("failed to create practice assignment: %v", err)
	}
	if asgn.AssignmentID == "" || asgn.QuestionID == "" {
		t.Fatalf("expected non-empty assignmentID and questionID")
	}
	if asgn.QuestionType != "READ_SELECT" {
		t.Fatalf("expected questionType READ_SELECT, got %s", asgn.QuestionType)
	}

	// Verify assignment can be retrieved
	retrievedAsgn, err := study.GetPracticeAssignment(ctx, "user-pr-1", asgn.AssignmentID)
	if err != nil {
		t.Fatalf("failed to get practice assignment: %v", err)
	}
	if retrievedAsgn.QuestionID != asgn.QuestionID {
		t.Errorf("expected question ID %s, got %s", asgn.QuestionID, retrievedAsgn.QuestionID)
	}

	// 2. Submit Correct Attempt using the assignment snapshot.
	var answer struct {
		IsReal bool `json:"isReal"`
	}
	if err := json.Unmarshal(asgn.CorrectAnswers, &answer); err != nil {
		t.Fatalf("assignment snapshot: %v", err)
	}
	correctResp := []byte(`{"isReal": false}`)
	if answer.IsReal {
		correctResp = []byte(`{"isReal": true}`)
	}
	attCorrect, err := study.RecordPracticeAttempt(ctx, "user-pr-1", asgn.AssignmentID, correctResp, 12)
	if err != nil {
		t.Fatalf("failed to record correct attempt: %v", err)
	}
	if !attCorrect.IsCorrect || attCorrect.Score != 1.0 {
		t.Errorf("expected correct attempt with score 1.0, got isCorrect=%v, score=%f", attCorrect.IsCorrect, attCorrect.Score)
	}
	if attCorrect.QuestionID != asgn.QuestionID {
		t.Errorf("expected QuestionID to be preserved in attempt: %s", attCorrect.QuestionID)
	}

	// Verify XP was awarded (15 XP)
	xp, err := study.GetXPProfile(ctx, "user-pr-1")
	if err != nil {
		t.Fatalf("failed to get xp profile: %v", err)
	}
	if xp.Total != 15 {
		t.Errorf("expected 15 XP for verified correct practice, got %d", xp.Total)
	}

	// 3. A consumed assignment cannot be replayed; issue a fresh one.
	asgn2, err := study.CreatePracticeAssignment(ctx, "user-pr-1", "READ_SELECT")
	if err != nil {
		t.Fatalf("failed to create second practice assignment: %v", err)
	}
	var answer2 struct {
		IsReal bool `json:"isReal"`
	}
	if err := json.Unmarshal(asgn2.CorrectAnswers, &answer2); err != nil {
		t.Fatalf("second assignment snapshot: %v", err)
	}
	wrongResp := []byte(`{"isReal": false}`)
	if !answer2.IsReal {
		wrongResp = []byte(`{"isReal": true}`)
	}
	attWrong, err := study.RecordPracticeAttempt(ctx, "user-pr-1", asgn2.AssignmentID, wrongResp, 10)
	if err != nil {
		t.Fatalf("failed to record wrong attempt: %v", err)
	}
	if attWrong.IsCorrect || attWrong.Score != 0.0 {
		t.Errorf("expected incorrect attempt with score 0.0, got isCorrect=%v, score=%f", attWrong.IsCorrect, attWrong.Score)
	}

	// Verify error was auto-saved into Error Notebook
	errList, err := study.GetErrors(ctx, "user-pr-1")
	if err != nil {
		t.Fatalf("failed to get errors: %v", err)
	}
	if len(errList) == 0 {
		t.Errorf("expected error to be auto-saved into error notebook on failed practice")
	}
}

func TestPracticeAssignmentOwnershipAndSingleUse(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := NewStudyService(store, theory, cat)
	ctx := context.Background()

	asgn, err := study.CreatePracticeAssignment(ctx, "owner-a", "READ_SELECT")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := study.GetPracticeAssignment(ctx, "owner-b", asgn.AssignmentID); err == nil {
		t.Fatal("another user must not read the assignment")
	}
	answer := []byte(`{"isReal": true}`)
	if _, err := study.RecordPracticeAttempt(ctx, "owner-a", asgn.AssignmentID, answer, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := study.RecordPracticeAttempt(ctx, "owner-a", asgn.AssignmentID, answer, 5); err == nil {
		t.Fatal("a consumed assignment must not be replayed")
	}
}

func TestGetAIUsageComputesConfiguredCost(t *testing.T) {
	t.Setenv("AI_PRICE_INPUT_PER_1M", "300")
	t.Setenv("AI_PRICE_OUTPUT_PER_1M", "500")
	t.Setenv("AI_PRICE_CURRENCY", "RUB")
	store := memory.New()
	ctx := context.Background()
	if err := store.Study().RecordAIUsage(ctx, &models.AIUsageEvent{
		ID: "ai-cost-1", Kind: "evaluate", Model: "deepseek-v4-flash",
		PromptTokens: 1_000_000, CompletionTokens: 1_000_000,
	}); err != nil {
		t.Fatal(err)
	}
	summary, err := NewStudyService(store, nil, nil).GetAIUsage(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Cost != 800 {
		t.Fatalf("cost = %v, want 800 RUB", summary.Cost)
	}
	if len(summary.Rows) != 1 || summary.Rows[0].Cost != 800 {
		t.Fatalf("rows = %+v", summary.Rows)
	}
}

func TestGetAIUsagePricesTTSRequests(t *testing.T) {
	t.Setenv("AI_PRICE_TTS_PER_REQUEST", "0.25")
	t.Setenv("AI_PRICE_CURRENCY", "RUB")
	store := memory.New()
	ctx := context.Background()
	for i := 0; i < 122; i++ {
		if err := store.Study().RecordAIUsage(ctx, &models.AIUsageEvent{
			ID: "tts-" + strconv.Itoa(i), Kind: "tts", Model: "yandex-speechkit",
		}); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := NewStudyService(store, nil, nil).GetAIUsage(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Cost < 30.49 || summary.Cost > 30.51 {
		t.Fatalf("tts cost = %v, want 30.50 RUB", summary.Cost)
	}
}

func TestPracticeAttemptReturnsCorrectAnswerAfterConsuming(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := NewStudyService(store, theory, cat)
	ctx := context.Background()
	userID := "user-practice-reveal-1"

	for _, qType := range []string{"READ_SELECT", "FILL_BLANKS", "C_TEST", "LISTEN_TYPE"} {
		asgn, err := study.CreatePracticeAssignment(ctx, userID, qType)
		if err != nil {
			t.Fatalf("CreatePracticeAssignment(%s): %v", qType, err)
		}
		rawAssignmentJSON, err := json.Marshal(asgn)
		if err != nil {
			t.Fatalf("marshal assignment: %v", err)
		}
		if strings.Contains(string(rawAssignmentJSON), "correctAnswers") {
			t.Fatalf("assignment response leaked correctAnswers for %s: %s", qType, string(rawAssignmentJSON))
		}

		// Submit an intentionally wrong answer so we also verify READ_SELECT handles false cleanly.
		var wrongPayload []byte
		if qType == "READ_SELECT" {
			var ca struct {
				IsReal bool `json:"isReal"`
			}
			_ = json.Unmarshal(asgn.CorrectAnswers, &ca)
			if ca.IsReal {
				wrongPayload = []byte(`{"isReal": false}`)
			} else {
				wrongPayload = []byte(`{"isReal": true}`)
			}
		} else {
			wrongPayload = []byte(`{"input": "zzzwrong"}`)
		}

		attempt, err := study.RecordPracticeAttempt(ctx, userID, asgn.AssignmentID, wrongPayload, 7)
		if err != nil {
			t.Fatalf("RecordPracticeAttempt(%s): %v", qType, err)
		}
		if attempt.IsCorrect {
			t.Fatalf("expected incorrect grade for %s wrong submission", qType)
		}
		if strings.TrimSpace(attempt.CorrectAnswer) == "" {
			t.Fatalf("expected non-empty CorrectAnswer for %s", qType)
		}
		if len(attempt.CorrectAnswers) == 0 {
			t.Fatalf("expected non-empty CorrectAnswers JSON for %s", qType)
		}
	}

	// Verify continuous READ_SELECT drills visit > 2 distinct questions and honor exclude.
	seen := make(map[string]bool)
	lastID := ""
	for i := 0; i < 5; i++ {
		asgn, err := study.CreatePracticeAssignment(ctx, "user-rotation-1", "READ_SELECT", lastID)
		if err != nil {
			t.Fatalf("CreatePracticeAssignment iter %d: %v", i, err)
		}
		if lastID != "" && asgn.QuestionID == lastID {
			t.Fatalf("iter %d repeated excluded questionId %q", i, lastID)
		}
		seen[asgn.QuestionID] = true
		lastID = asgn.QuestionID
		if _, err := study.RecordPracticeAttempt(ctx, "user-rotation-1", asgn.AssignmentID, []byte(`{"isReal": true}`), 3); err != nil {
			t.Fatalf("RecordPracticeAttempt iter %d: %v", i, err)
		}
	}
	if len(seen) <= 2 {
		t.Fatalf("expected rotation across >2 distinct questions, only saw %d: %v", len(seen), seen)
	}
}
