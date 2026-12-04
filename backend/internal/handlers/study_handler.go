package handlers

import (
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"det-academy-backend/internal/service"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type StudyHandler struct {
	studyService *service.StudyService
	limits       *service.LimitGuard
}

func NewStudyHandler(studyService *service.StudyService) *StudyHandler {
	return &StudyHandler{studyService: studyService}
}

// SetLimitGuard enables the IP/device quota for speaking submissions.
func (h *StudyHandler) SetLimitGuard(guard *service.LimitGuard) {
	h.limits = guard
}

// --- Goals & Study Plan ---

func (h *StudyHandler) GetGoals(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	goal, err := h.studyService.GetGoals(r.Context(), userID)
	if err != nil {
		if errors.Is(err, service.ErrGoalsNotConfigured) {
			RespondJSON(w, http.StatusOK, map[string]interface{}{
				"configured": false,
				"goal":       nil,
			})
			return
		}
		log.Printf("[Study] get goals error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load study goals")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"configured": true,
		"goal":       goal,
	})
}

func (h *StudyHandler) UpdateGoals(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req models.UpdateGoalsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	goal, err := h.studyService.UpdateGoals(r.Context(), userID, req)
	if err != nil {
		log.Printf("[Study] update goals error: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to update study goals"))
		return
	}

	RespondJSON(w, http.StatusOK, goal)
}

func (h *StudyHandler) GetStudyPlan(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	plan, err := h.studyService.GetStudyPlan(r.Context(), userID)
	if err != nil {
		if errors.Is(err, service.ErrGoalsNotConfigured) {
			RespondJSON(w, http.StatusOK, models.StudyPlanResponse{Configured: false})
			return
		}
		log.Printf("[Study] get study plan error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load study plan")
		return
	}

	RespondJSON(w, http.StatusOK, plan)
}

func (h *StudyHandler) GetWeeklyStudyPlan(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	plan, err := h.studyService.GetWeeklyStudyPlan(r.Context(), userID)
	if err != nil {
		if errors.Is(err, service.ErrGoalsNotConfigured) {
			RespondJSON(w, http.StatusOK, models.WeeklyPlanResponse{Configured: false, Days: []models.WeeklyPlanDay{}})
			return
		}
		log.Printf("[Study] get weekly study plan error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load weekly study plan")
		return
	}

	RespondJSON(w, http.StatusOK, plan)
}

// --- Skill Analytics ---

func (h *StudyHandler) GetSkillAnalytics(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	analytics, err := h.studyService.GetSkillAnalytics(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get skill analytics error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load skill analytics")
		return
	}

	RespondJSON(w, http.StatusOK, analytics)
}

// --- Error Notebook ---

func (h *StudyHandler) GetErrors(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	errorsList, err := h.studyService.GetErrors(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get errors error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load error notebook")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"errors": errorsList,
		"total":  len(errorsList),
	})
}

func (h *StudyHandler) SaveError(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req models.SaveErrorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	item, err := h.studyService.SaveError(r.Context(), userID, req)
	if err != nil {
		log.Printf("[Study] save error failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to save error entry"))
		return
	}

	RespondJSON(w, http.StatusCreated, item)
}

func (h *StudyHandler) RecallError(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	errorID := chi.URLParam(r, "id")
	if errorID == "" {
		RespondError(w, http.StatusBadRequest, "error id is required")
		return
	}

	var req models.RecallErrorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.studyService.RecallError(r.Context(), userID, errorID, req.Answer)
	if err != nil {
		log.Printf("[Study] recall error failed: %v", err)
		RespondError(w, http.StatusNotFound, sanitizeClientError(err, "error entry not found"))
		return
	}

	RespondJSON(w, http.StatusOK, resp)
}

func (h *StudyHandler) DeleteError(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	errorID := chi.URLParam(r, "id")
	if errorID == "" {
		RespondError(w, http.StatusBadRequest, "error id is required")
		return
	}

	if err := h.studyService.DeleteError(r.Context(), userID, errorID); err != nil {
		log.Printf("[Study] delete error failed: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to delete error entry")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// GenerateErrorTutor serves POST /api/v1/user/errors/tutor
func (h *StudyHandler) GenerateErrorTutor(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req models.ErrorTutorRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req)
	}

	resp, err := h.studyService.GenerateErrorTutor(r.Context(), userID, req)
	if err != nil {
		log.Printf("[Study] error tutor failed for user %s: %v", userID, err)
		RespondError(w, http.StatusInternalServerError, "failed to generate AI tutor analysis")
		return
	}
	RespondJSON(w, http.StatusOK, resp)
}

// --- Spaced Repetition (SRS) ---

func (h *StudyHandler) GetStreak(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("utc_offset_minutes"))
	streak, err := h.studyService.GetStreak(r.Context(), userID, offset)
	if err != nil {
		log.Printf("[Study] get streak error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load streak")
		return
	}
	RespondJSON(w, http.StatusOK, streak)
}

// GetDashboard returns the single aggregate payload used by the authenticated
// dashboard. Mutations and fallback screens keep using their own endpoints.
func (h *StudyHandler) GetDashboard(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("utc_offset_minutes"))
	dashboard, err := h.studyService.GetDashboard(r.Context(), userID, offset)
	if err != nil {
		log.Printf("[Study] get dashboard error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load dashboard")
		return
	}
	RespondJSON(w, http.StatusOK, dashboard)
}

func (h *StudyHandler) RecordActivity(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	var req models.RecordActivityRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	streak, err := h.studyService.RecordActivity(r.Context(), userID, req.Source, req.UTCOffsetMinutes)
	if err != nil {
		log.Printf("[Study] record activity error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to record activity")
		return
	}
	RespondJSON(w, http.StatusOK, streak)
}

func (h *StudyHandler) GetSRSState(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	state, err := h.studyService.GetSRSState(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get srs state error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load srs state")
		return
	}

	RespondJSON(w, http.StatusOK, state)
}

func (h *StudyHandler) ReviewSRSCard(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req models.ReviewSRSCardRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res, err := h.studyService.ReviewSRSCard(r.Context(), userID, req)
	if err != nil {
		log.Printf("[Study] review srs card failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to review card"))
		return
	}

	RespondJSON(w, http.StatusOK, res)
}

func (h *StudyHandler) GetWeeklyReport(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	report, err := h.studyService.GetWeeklyReport(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get weekly report error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load weekly report")
		return
	}
	RespondJSON(w, http.StatusOK, report)
}

func (h *StudyHandler) CompletePlanTask(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	taskID := chi.URLParam(r, "id")
	if err := h.studyService.CompletePlanTask(r.Context(), userID, taskID); err != nil {
		log.Printf("[Study] complete plan task failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to complete task"))
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}

// GetCoachReport returns the speaking/writing coaching view of an attempt.
func (h *StudyHandler) GetCoachReport(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		RespondError(w, http.StatusBadRequest, "session id is required")
		return
	}

	report, err := h.studyService.BuildCoachReport(r.Context(), sessionID, userID)
	if err != nil {
		RespondError(w, http.StatusForbidden, "attempt is not available")
		return
	}
	RespondJSON(w, http.StatusOK, report)
}

// SaveCoachErrors creates repeatable Error Notebook entries from the coaching
// report of an attempt.
func (h *StudyHandler) SaveCoachErrors(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		RespondError(w, http.StatusBadRequest, "session id is required")
		return
	}

	created, err := h.studyService.SaveCoachErrors(r.Context(), sessionID, userID)
	if err != nil {
		RespondError(w, http.StatusForbidden, "attempt is not available")
		return
	}
	RespondJSON(w, http.StatusOK, map[string]int{"created": created})
}

// GetXPProfile returns the XP total, the weekly league and the ledger history.
func (h *StudyHandler) GetXPProfile(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	profile, err := h.studyService.GetXPProfile(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load xp profile")
		return
	}
	RespondJSON(w, http.StatusOK, profile)
}

// GetPracticeAssignment returns a server-issued practice drill assignment without answer keys.
func (h *StudyHandler) GetPracticeAssignment(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	questionType := r.URL.Query().Get("type")
	if questionType == "" {
		RespondError(w, http.StatusBadRequest, "type query parameter is required")
		return
	}

	excludeQuestionID := strings.TrimSpace(r.URL.Query().Get("exclude"))
	var (
		asgn *models.PracticeAssignment
		err  error
	)
	if excludeQuestionID != "" {
		asgn, err = h.studyService.CreatePracticeAssignment(r.Context(), userID, questionType, excludeQuestionID)
	} else {
		asgn, err = h.studyService.CreatePracticeAssignment(r.Context(), userID, questionType)
	}
	if err != nil {
		if errors.Is(err, service.ErrDailyLimitReached) {
			RespondError(w, http.StatusTooManyRequests, "Дневной лимит заданий исчерпан. Возвращайтесь завтра.")
			return
		}
		log.Printf("[Study] create practice assignment failed: %v", err)
		RespondError(w, http.StatusNotFound, sanitizeClientError(err, "practice assignment is unavailable"))
		return
	}
	RespondJSON(w, http.StatusOK, asgn)
}

// GetAdaptivePractice returns the error-driven practice set.
func (h *StudyHandler) GetAdaptivePractice(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	plan, err := h.studyService.AdaptivePractice(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to build adaptive practice")
		return
	}
	RespondJSON(w, http.StatusOK, plan)
}

// RecordPracticeAttempt records an exercise attempt from Practice Hub.
func (h *StudyHandler) RecordPracticeAttempt(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req struct {
		AssignmentID string          `json:"assignmentId"`
		UserResponse json.RawMessage `json:"userResponse"`
		TimeSpentSec int             `json:"timeSpentSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	if req.AssignmentID == "" {
		RespondError(w, http.StatusBadRequest, "assignmentId is required for server-graded practice")
		return
	}

	asgn, err := h.studyService.GetPracticeAssignment(r.Context(), userID, req.AssignmentID)
	if err != nil {
		RespondError(w, http.StatusNotFound, "practice assignment not found or already submitted")
		return
	}
	limitConsumed := false
	var limitWindow time.Time
	if service.IsSpeakingQuestionType(asgn.QuestionType) && h.limits != nil {
		window, ok := CheckDailyLimitWindow(w, r, h.limits, service.LimitScopeSpeaking)
		if !ok {
			return
		}
		limitConsumed = true
		limitWindow = window
		defer func() {
			if limitConsumed {
				RefundDailyLimit(r, h.limits, service.LimitScopeSpeaking, limitWindow)
			}
		}()
	}

	attempt, err := h.studyService.RecordPracticeAttempt(
		r.Context(), userID, req.AssignmentID, req.UserResponse, req.TimeSpentSec,
	)
	if err != nil {
		if errors.Is(err, repository.ErrPracticeAssignmentUnavailable) {
			RespondError(w, http.StatusConflict, "practice assignment was already submitted")
			return
		}
		if errors.Is(err, service.ErrDailyLimitReached) {
			RespondError(w, http.StatusTooManyRequests, "Дневной лимит разговорных заданий исчерпан. Возвращайтесь завтра.")
			return
		}
		log.Printf("[Study] record practice attempt error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to record practice attempt")
		return
	}
	limitConsumed = false
	RespondJSON(w, http.StatusOK, attempt)
}

// RecordTypingAttempt records a completed typing trainer session.
func (h *StudyHandler) RecordTypingAttempt(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req struct {
		WPM         int     `json:"wpm"`
		Accuracy    float64 `json:"accuracy"`
		Mode        string  `json:"mode"`
		DurationSec int     `json:"durationSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	attempt, err := h.studyService.RecordTypingAttempt(
		r.Context(), userID, req.WPM, req.Accuracy, req.Mode, req.DurationSec,
	)
	if err != nil {
		log.Printf("[Study] record typing attempt failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to record typing attempt"))
		return
	}
	RespondJSON(w, http.StatusOK, attempt)
}

// GetTypingHistory returns best WPM and recent typing attempts.
func (h *StudyHandler) GetTypingHistory(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	bestWPM, attempts, err := h.studyService.GetTypingHistory(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get typing history error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load typing history")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"bestWpm":  bestWPM,
		"attempts": attempts,
	})
}

// GetSkillMastery returns aggregated mastery scores across skills.
func (h *StudyHandler) GetSkillMastery(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	mastery, err := h.studyService.GetSkillMastery(r.Context(), userID)
	if err != nil {
		log.Printf("[Study] get skill mastery error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load skill mastery")
		return
	}
	RespondJSON(w, http.StatusOK, mastery)
}

// GetDailyLimits reports the remaining daily allowance for expensive actions.
func (h *StudyHandler) GetDailyLimits(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	limits, err := h.studyService.GetDailyLimits(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load daily limits")
		return
	}
	RespondJSON(w, http.StatusOK, limits)
}

// GetPlacement returns the level estimated by the onboarding diagnostic.
func (h *StudyHandler) GetPlacement(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	placement, err := h.studyService.GetPlacement(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load placement")
		return
	}
	RespondJSON(w, http.StatusOK, placement)
}

// GetAIUsage reports provider tokens and cost for the admin dashboard.
func (h *StudyHandler) GetAIUsage(w http.ResponseWriter, r *http.Request) {
	days := 7
	if raw := r.URL.Query().Get("days"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			days = parsed
		}
	}
	summary, err := h.studyService.GetAIUsage(r.Context(), days)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load AI usage")
		return
	}
	RespondJSON(w, http.StatusOK, summary)
}

func (h *StudyHandler) ExportMyData(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	data, err := h.studyService.ExportUserData(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to export user data")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="det-academy-data-export.json"`)
	w.Header().Set("Cache-Control", "no-store")
	RespondJSON(w, http.StatusOK, data)
}

func (h *StudyHandler) GetShortlist(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	res, err := h.studyService.GetShortlist(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load shortlist")
		return
	}
	RespondJSON(w, http.StatusOK, res)
}

func (h *StudyHandler) SaveShortlistItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	var req models.SaveShortlistRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	item, err := h.studyService.SaveShortlistItem(r.Context(), userID, req)
	if err != nil {
		log.Printf("[Study] save shortlist item failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to save shortlist item"))
		return
	}
	RespondJSON(w, http.StatusOK, item)
}

func (h *StudyHandler) DeleteShortlistItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	instID := chi.URLParam(r, "id")
	if instID == "" {
		RespondError(w, http.StatusBadRequest, "institution id is required")
		return
	}
	if err := h.studyService.RemoveShortlistItem(r.Context(), userID, instID); err != nil {
		log.Printf("[Study] delete shortlist item failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to remove shortlist item"))
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
