package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"det-academy-backend/internal/ai"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"

	"github.com/google/uuid"
)

type emptyTranscriptTranscriber struct{}

func (emptyTranscriptTranscriber) Name() string { return "empty-stt" }
func (emptyTranscriptTranscriber) Transcribe(context.Context, string, string) (string, error) {
	return "", fmt.Errorf("speechkit: %w", ai.ErrEmptyTranscript)
}

func TestWave1AThresholdsAndRoundTrip(t *testing.T) {
	if got := ThetaToDetScore(-3.0); got != 10 {
		t.Fatalf("ThetaToDetScore(-3.0) = %d, want 10", got)
	}
	if got := ThetaToDetScore(0.0); got != 105 {
		t.Fatalf("ThetaToDetScore(0.0) = %d, want 105", got)
	}
	if got := ThetaToDetScore(2.0); got < 140 {
		t.Fatalf("ThetaToDetScore(2.0) = %d, want >= 140", got)
	}
	if got := ThetaToDetScore(3.0); got != 160 {
		t.Fatalf("ThetaToDetScore(3.0) = %d, want 160", got)
	}
	if theta := DetScoreToTheta(10); math.Abs(theta-(-3.0)) > 0.01 {
		t.Fatalf("DetScoreToTheta(10) = %v, want -3.0", theta)
	}
	if theta := DetScoreToTheta(105); theta != 0.0 {
		t.Fatalf("DetScoreToTheta(105) = %v, want 0.0", theta)
	}
	if diff := ComputeNextDifficulty("A2", 1.0); diff != "B1" {
		t.Fatalf("ComputeNextDifficulty(A2, 1.0) = %q, want B1", diff)
	}
	if diff := ComputeNextDifficulty("C1", 0.0); diff != "B2" {
		t.Fatalf("ComputeNextDifficulty(C1, 0.0) = %q, want B2", diff)
	}
}

func TestWave1ASubmitStageIgnoresSpoofedAccuracy(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	ctx := context.Background()

	userID := uuid.NewString()
	session, _, err := cat.StartSession(ctx, userID, "Candidate", "A2", "diagnostic")
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if session.Theta >= -1.0 {
		t.Fatalf("expected initial A2 theta near -1.8, got %v", session.Theta)
	}

	updated, _, err := cat.SubmitStageResult(ctx, session.ID, userID, models.StageCompleteRequest{
		StageName: "READ_SELECT",
		Accuracy:  1.0, // Spoofed accuracy with zero recorded answers
	})
	if err != nil {
		t.Fatalf("SubmitStageResult: %v", err)
	}
	if updated.DifficultyLevel != "A2" {
		t.Fatalf("spoofed client accuracy promoted empty stage to %q, want A2", updated.DifficultyLevel)
	}
}

func TestWave1ADeleteSessionAudioRequiresCompleted(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	ctx := context.Background()

	userID := uuid.NewString()
	session, _, err := cat.StartSession(ctx, userID, "Candidate", "B1", "diagnostic")
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if _, err := cat.DeleteSessionAudioAssets(ctx, session.ID, userID); !errors.Is(err, ErrSessionNotCompleted) {
		t.Fatalf("expected ErrSessionNotCompleted on IN_PROGRESS session, got %v", err)
	}
}

func TestWave1AReviewSkillReadThenSpeak(t *testing.T) {
	if got := reviewSkillForStage("READ_THEN_SPEAK"); got != "speaking" {
		t.Fatalf("reviewSkillForStage(READ_THEN_SPEAK) = %q, want speaking", got)
	}
	if got := reviewSkillForStage("READ_SELECT"); got != "reading" {
		t.Fatalf("reviewSkillForStage(READ_SELECT) = %q, want reading", got)
	}
	zero := 0
	skills, _, _ := buildReviewPlan(&models.TestSession{
		ReadingScore: &zero, ListeningScore: &zero, WritingScore: &zero, SpeakingScore: &zero,
	}, []models.ReviewItem{
		{QuestionType: "READ_THEN_SPEAK", StageName: "READ_THEN_SPEAK", IsCorrect: true},
	})
	for _, skill := range skills {
		if skill.Name == "reading" && skill.Total != 0 {
			t.Fatalf("READ_THEN_SPEAK counted under reading: %+v", skill)
		}
		if skill.Name == "speaking" && (skill.Total != 1 || skill.Correct != 1) {
			t.Fatalf("READ_THEN_SPEAK missing from speaking: %+v", skill)
		}
	}
}

func TestWave1ACompleteSessionWeightsDifficultyAndKeepsInsufficient(t *testing.T) {
	store := memory.New()
	theory := NewTheoryService(store.Theory())
	cat := NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	ctx := context.Background()

	userID := uuid.NewString()
	session := &models.TestSession{
		ID:              uuid.NewString(),
		UserID:          userID,
		CandidateName:   "Weighted Tester",
		Status:          "IN_PROGRESS",
		StageName:       "COMPLETED",
		CurrentStage:    len(StageSequence) + 1,
		DifficultyLevel: "B1",
		Mode:            "diagnostic",
		CreatedAt:       time.Now().UTC(),
	}
	if err := store.Sessions().Create(ctx, session); err != nil {
		t.Fatalf("create session: %v", err)
	}

	makeQuestion := func(id, qType, band string) []byte {
		q := models.Question{ID: id, Type: qType, DifficultyBand: band}
		b, _ := json.Marshal(q)
		return b
	}
	assignments := []models.SessionQuestion{
		{SessionID: session.ID, QuestionID: "q-r", StageName: "READ_SELECT", Position: 0, IssuedAt: time.Now().UTC(), QuestionSnapshot: makeQuestion("q-r", "READ_SELECT", "B1"), DeadlineAt: time.Now().Add(time.Minute)},
		{SessionID: session.ID, QuestionID: "q-l", StageName: "LISTEN_TYPE", Position: 1, IssuedAt: time.Now().UTC(), QuestionSnapshot: makeQuestion("q-l", "LISTEN_TYPE", "C1"), DeadlineAt: time.Now().Add(time.Minute)},
		{SessionID: session.ID, QuestionID: "q-w", StageName: "WRITE_PHOTO", Position: 2, IssuedAt: time.Now().UTC(), QuestionSnapshot: makeQuestion("q-w", "WRITE_PHOTO", "B1"), DeadlineAt: time.Now().Add(time.Minute)},
		{SessionID: session.ID, QuestionID: "q-s", StageName: "SPEAK_PHOTO", Position: 3, IssuedAt: time.Now().UTC(), QuestionSnapshot: makeQuestion("q-s", "SPEAK_PHOTO", "B1"), DeadlineAt: time.Now().Add(time.Minute)},
	}
	if err := store.Sessions().AssignQuestions(ctx, assignments); err != nil {
		t.Fatalf("assign questions: %v", err)
	}

	tVal := true
	fVal := false
	responses := []*models.QuestionResponse{
		{ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-r", UserResponse: json.RawMessage(`"ok"`), IsCorrect: &tVal, RawScore: 0.75, CreatedAt: time.Now().UTC()},
		{ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-l", UserResponse: json.RawMessage(`"ok"`), IsCorrect: &tVal, RawScore: 0.75, CreatedAt: time.Now().UTC()},
		{ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-w", UserResponse: json.RawMessage(`"hi"`), IsCorrect: &fVal, RawScore: 0.05, CreatedAt: time.Now().UTC()},
		{ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-s", UserResponse: json.RawMessage(`"{}"`), IsCorrect: &fVal, RawScore: 0.0, CreatedAt: time.Now().UTC()},
	}
	for _, r := range responses {
		if err := store.Sessions().RecordResponse(ctx, r); err != nil {
			t.Fatalf("record response %s: %v", r.QuestionID, err)
		}
	}

	_ = store.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-w", QuestionType: "WRITE_PHOTO",
		Status: "INSUFFICIENT", Score: 0.05, FeedbackStatus: "completed", CreatedAt: time.Now().UTC(),
	})
	_ = store.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-s", QuestionType: "SPEAK_PHOTO",
		Status: "EMPTY", Score: 0.0, FeedbackStatus: "completed", CreatedAt: time.Now().UTC(),
	})

	res, err := cat.CompleteSession(ctx, session.ID, userID, models.CompleteSessionRequest{})
	if err != nil {
		t.Fatalf("CompleteSession: %v", err)
	}
	if res.Scores.Speaking != 10 {
		t.Fatalf("EMPTY speaking should measure as 10, got %d (notMeasured=%v)", res.Scores.Speaking, res.Scores.NotMeasured)
	}
	if res.Scores.Writing <= 0 {
		t.Fatalf("INSUFFICIENT writing should be measured, got %d (notMeasured=%v)", res.Scores.Writing, res.Scores.NotMeasured)
	}
	if res.Scores.Listening <= res.Scores.Reading {
		t.Fatalf("0.75 on C1 listening (%d) must exceed 0.75 on B1 reading (%d)", res.Scores.Listening, res.Scores.Reading)
	}
	if len(res.Scores.NotMeasured) != 1 || res.Scores.NotMeasured[0] != "overall" {
		t.Fatalf("only overall (<8 items) should be unmeasured, got %v", res.Scores.NotMeasured)
	}
}

func TestWave1AGradeListenTypeAndHighlight(t *testing.T) {
	ltQ := &models.Question{
		Type:           "LISTEN_TYPE",
		CorrectAnswers: json.RawMessage(`{"expectedSentence":"The university library opens at nine."}`),
	}
	ok, score, handled := GradeClosedItem(ltQ, json.RawMessage(`{"input":"the university library opens at nine"}`))
	if !handled || !ok || score < 0.99 {
		t.Fatalf("LISTEN_TYPE normalization failed: handled=%v ok=%v score=%v", handled, ok, score)
	}

	irQ := &models.Question{
		Type:           "INTERACTIVE_READING",
		CorrectAnswers: json.RawMessage(`{"gapCorrect":"transit","sentenceCorrectIndex":1,"mainIdeaCorrectIndex":2,"titleCorrectIndex":0,"highlightCorrect":"The new transit line cut commute times across the eastern district."}`),
	}
	// 3 of the other 4 subtasks correct + rejected tiny highlight "the" -> 3/5 = 0.60 (< 0.75)
	ok, score, handled = GradeClosedItem(irQ, json.RawMessage(`{"gap":"transit","sentenceIndex":1,"mainIdeaIndex":2,"titleIndex":3,"highlightSentence":"the"}`))
	if !handled || ok || score >= 0.75 {
		t.Fatalf("tiny highlight 'the' was accepted: ok=%v score=%v", ok, score)
	}
	ok, score, handled = GradeClosedItem(irQ, json.RawMessage(`{"gap":"transit","sentenceIndex":1,"mainIdeaIndex":2,"titleIndex":3,"highlightSentence":"The new transit line cut commute times across the eastern district"}`))
	if !handled || !ok || score < 0.75 {
		t.Fatalf("valid highlight rejected: ok=%v score=%v", ok, score)
	}
}

func TestWave1AEvaluatorAndRubricHardening(t *testing.T) {
	ev := NewEvaluator()
	shortRes := ev.EvaluateSpeaking("s1", "q1", "SPEAK_PHOTO", "hello world yes", 30.0, nil)
	if shortRes.Status != "INSUFFICIENT" {
		t.Fatalf("3 words over 30s must be INSUFFICIENT, got %q", shortRes.Status)
	}

	dedupText := "Sustainable cities require sustainable infrastructure and sustainable planning across many sustainable communities today with long steady delivery."
	dedupRes := ev.EvaluateSpeaking("s1", "q2", "SPEAKING_SAMPLE", dedupText, 25.0, nil)
	seenSustainable := 0
	for _, w := range dedupRes.AcademicWords {
		if w == "sustainable" {
			seenSustainable++
		}
	}
	if seenSustainable != 1 {
		t.Fatalf("AcademicWords not deduplicated: %v", dedupRes.AcademicWords)
	}

	utf8Sample := "Привет мир! Sustainable city requires sustainable policy and sustainable action with sustainable tools."
	spans := buildEvidenceSpans(utf8Sample)
	for _, sp := range spans {
		if !utf8.ValidString(sp.Text) || sp.Start < 0 || sp.End <= sp.Start {
			t.Fatalf("invalid UTF-8 evidence span: %+v", sp)
		}
	}

	// Score rounds up to 0.80 from 0.796 -> band must agree with rounded 0.80 ("сильная сторона")
	rubricTarget := &models.EvaluationResult{
		Score:            0.796,
		RelevanceScore:   0.796,
		LexicalDiversity: 0.796,
		SpeechRate:       130,
	}
	BuildSpeakingRubric(rubricTarget, "First sentence is here.")
	for _, crit := range rubricTarget.Rubric {
		if crit.Score >= 0.8 && crit.Band != "сильная сторона" {
			t.Fatalf("criterion %s has score %.2f but band %q", crit.Key, crit.Score, crit.Band)
		}
	}
}

func TestWave1AEvaluationQueueEmptyAndResponseID(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	session := &models.TestSession{
		ID: uuid.NewString(), UserID: uuid.NewString(), Status: "IN_PROGRESS",
		StageName: "SPEAKING_SAMPLE", CurrentStage: 13, DifficultyLevel: "B1",
	}
	_ = store.Sessions().Create(ctx, session)
	_ = store.Sessions().RecordResponse(ctx, &models.QuestionResponse{
		ID: "resp-123", SessionID: session.ID, QuestionID: "q-sp-1", CreatedAt: time.Now().UTC(),
	})
	eval := &models.EvaluationResult{
		ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-sp-1", ResponseID: "resp-123",
		QuestionType: "SPEAKING_SAMPLE", Status: "PENDING", SpeakingDuration: 15,
		FeedbackStatus: "queued", CreatedAt: time.Now().UTC(),
	}
	_ = store.Sessions().SaveEvaluation(ctx, eval)
	_ = store.Sessions().CreateEvaluationJob(ctx, &models.EvaluationJob{
		ID: uuid.NewString(), SessionID: session.ID, QuestionID: "q-sp-1",
		EvaluationID: eval.ID, AudioPath: "/tmp/silence.webm", Status: "queued", MaxAttempts: 3,
		NextAttemptAt: time.Now().Add(-time.Second), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})

	q := NewEvaluationQueue(store.Sessions(), store.Questions(), emptyTranscriptTranscriber{}, nil)
	q.requireNeural = true // EMPTY answers must stay EMPTY instead of becoming "unsupported"

	claimed, err := store.Sessions().ClaimEvaluationJob(ctx)
	if err != nil {
		t.Fatalf("ClaimEvaluationJob: %v", err)
	}
	q.processJob(ctx, claimed)

	evals, _ := store.Sessions().GetSessionEvaluations(ctx, session.ID)
	if len(evals) != 1 {
		t.Fatalf("expected 1 evaluation, got %d", len(evals))
	}
	got := evals[0]
	if got.Status != "EMPTY" || got.Score != 0 || got.FeedbackStatus != "completed" {
		t.Fatalf("expected EMPTY/0/completed, got %+v", got)
	}
	if got.ResponseID != "resp-123" {
		t.Fatalf("ResponseID lost: got %q, want resp-123", got.ResponseID)
	}
	stats, _ := store.Sessions().EvaluationQueueStats(ctx)
	if stats.Queued != 0 || stats.RetryableFailed != 0 {
		t.Fatalf("empty transcript job must not be retried: %+v", stats)
	}
	if !strings.Contains(got.CEFRLevel, "Pre-A1") {
		t.Fatalf("expected Pre-A1, got %q", got.CEFRLevel)
	}
}
