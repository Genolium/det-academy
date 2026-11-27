package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"det-academy-backend/internal/handlers"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"

	"github.com/go-chi/chi/v5"
)

func uploadCustomAudio(t *testing.T, r http.Handler, token, sessionID, questionID, durationStr string, payload []byte) *httptest.ResponseRecorder {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("audio", "answer.webm")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = part.Write(payload)
	_ = writer.WriteField("questionId", questionID)
	_ = writer.WriteField("durationSec", durationStr)
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/test/sessions/"+sessionID+"/audio", body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestWave1AUploadAudioValidation(t *testing.T) {
	r, _, _ := setupTestRouter()
	token := loginIntegrityStudent(t, r)
	sessionID := startIntegritySession(t, r, token)
	ids := getCurrentQuestionIDs(t, r, token, sessionID)

	// Invalid magic bytes (HTML disguised as audio/webm)
	w := uploadCustomAudio(t, r, token, sessionID, ids[0], "10", []byte("<html>not real audio</html>"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-audio magic bytes, got %d: %s", w.Code, w.Body.String())
	}

	// Invalid duration values
	validWebM := []byte("\x1a\x45\xdf\xa3valid-webm-header")
	for _, badDur := range []string{"NaN", "-5", "301", "999"} {
		dw := uploadCustomAudio(t, r, token, sessionID, ids[0], badDur, validWebM)
		if dw.Code != http.StatusBadRequest {
			t.Fatalf("durationSec=%q must return 400, got %d: %s", badDur, dw.Code, dw.Body.String())
		}
	}
}

func TestWave1ADeleteSessionAudioConflictWhileInProgress(t *testing.T) {
	store := memory.New()
	authService := service.NewAuthService(store.Users(), "unit-test-only", store.OAuthTransactions())
	theoryService := service.NewTheoryService(store.Theory())
	catService := service.NewCATService(
		store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theoryService, store.Study(),
	)
	mediaHandler := handlers.NewMediaHandler(catService, t.TempDir())

	localRouter := chi.NewRouter()
	localRouter.With(handlers.AuthMiddleware(authService)).Delete("/api/v1/coach/{sessionId}/audio", mediaHandler.DeleteSessionAudio)

	user, token, err := authService.Register(context.Background(), models.RegisterRequest{
		Email:    fmt.Sprintf("w1a-del-%d@example.com", time.Now().UnixNano()),
		Password: "password123",
		Name:     "Audio Delete Tester",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	sess, _, err := catService.StartSession(context.Background(), user.ID, "Audio Delete Tester", "B1", "diagnostic")
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/coach/"+sess.ID+"/audio", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	localRouter.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("DELETE audio on IN_PROGRESS session must return 409, got %d: %s", w.Code, w.Body.String())
	}
}

func TestWave1ACertificateServiceRejectsTimeoutOrLowCoverage(t *testing.T) {
	r, _, store := setupTestRouter()
	token := loginIntegrityStudent(t, r)
	user, err := store.Users().GetByEmail(context.Background(), "student@det-academy.com")
	if err != nil {
		t.Fatalf("load user: %v", err)
	}
	for _, slug := range service.LessonSlugs {
		if err := store.Theory().SetProgress(context.Background(), user.ID, slug, true); err != nil {
			t.Fatalf("set theory: %v", err)
		}
	}

	overall, rScore, lScore, wScore, sScore := 130, 130, 130, 130, 130
	seedSession := func(suffix string) *models.TestSession {
		sess := &models.TestSession{
			ID: fmt.Sprintf("w1a-cert-%s-%d", suffix, time.Now().UnixNano()), UserID: user.ID,
			CandidateName: "Tester", Status: "COMPLETED", StageName: "COMPLETED", Mode: "full",
			OverallScore: &overall, ReadingScore: &rScore, ListeningScore: &lScore, WritingScore: &wScore, SpeakingScore: &sScore,
			LiteracyScore: &rScore, ComprehensionScore: &lScore, ProductionScore: &wScore, ConversationScore: &sScore,
			CompletedAt: ptrTime(time.Now()),
		}
		if err := store.Sessions().Create(context.Background(), sess); err != nil {
			t.Fatalf("seed session: %v", err)
		}
		return sess
	}

	issueCert := func(sessionID string) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(map[string]string{"testSessionId": sessionID})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/certificates/", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	timeoutSess := seedSession("timeout")
	_ = store.Sessions().RecordEvent(context.Background(), &models.SessionEvent{
		ID: "evt-1", SessionID: timeoutSess.ID, EventType: "AUDIO_REJECTED_DEADLINE", StageName: "SPEAK_PHOTO", CreatedAt: time.Now(),
	})
	if w := issueCert(timeoutSess.ID); w.Code != http.StatusBadRequest {
		t.Fatalf("session with AUDIO_REJECTED_DEADLINE must not earn certificate, got %d: %s", w.Code, w.Body.String())
	}

	lowCovSess := seedSession("lowcov")
	_ = store.Sessions().AssignQuestions(context.Background(), []models.SessionQuestion{
		{SessionID: lowCovSess.ID, QuestionID: "q1", StageName: "READ_SELECT", Position: 0, IssuedAt: time.Now().UTC(), DeadlineAt: time.Now()},
		{SessionID: lowCovSess.ID, QuestionID: "q2", StageName: "READ_SELECT", Position: 1, IssuedAt: time.Now().UTC(), DeadlineAt: time.Now()},
	})
	_ = store.Sessions().RecordResponse(context.Background(), &models.QuestionResponse{
		ID: "resp-1", SessionID: lowCovSess.ID, QuestionID: "q1", UserResponse: json.RawMessage(`"x"`), RawScore: 1, CreatedAt: time.Now(),
	})
	if w := issueCert(lowCovSess.ID); w.Code != http.StatusBadRequest {
		t.Fatalf("session with 50%% coverage must not earn certificate, got %d: %s", w.Code, w.Body.String())
	}
}
