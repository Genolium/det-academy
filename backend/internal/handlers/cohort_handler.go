package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"

	"github.com/go-chi/chi/v5"
)

type CohortHandler struct {
	service *service.CohortService
}

func NewCohortHandler(svc *service.CohortService) *CohortHandler {
	return &CohortHandler{service: svc}
}

func respondCohortError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrCohortNotFound), errors.Is(err, service.ErrEvaluationNotFound):
		RespondError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrCohortForbidden):
		RespondError(w, http.StatusForbidden, "access denied")
	case errors.Is(err, service.ErrInvalidCohortInput):
		RespondError(w, http.StatusBadRequest, err.Error())
	default:
		RespondError(w, http.StatusInternalServerError, fallback)
	}
}

func (h *CohortHandler) CreateCohort(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req models.CreateCohortRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cohort, err := h.service.CreateCohort(r.Context(), userID, req)
	if err != nil {
		respondCohortError(w, err, "failed to create cohort")
		return
	}
	RespondJSON(w, http.StatusCreated, cohort)
}

func (h *CohortHandler) ListTeacherCohorts(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	cohorts, err := h.service.ListTeacherCohorts(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load cohorts")
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"cohorts": cohorts})
}

func (h *CohortHandler) GetCohortWorkspace(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	role := GetRoleFromContext(r.Context())
	cohortID := chi.URLParam(r, "id")
	ws, err := h.service.GetCohortWorkspace(r.Context(), userID, role, cohortID)
	if err != nil {
		respondCohortError(w, err, "failed to load cohort workspace")
		return
	}
	RespondJSON(w, http.StatusOK, ws)
}

func (h *CohortHandler) CreateAssignment(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	role := GetRoleFromContext(r.Context())
	cohortID := chi.URLParam(r, "id")
	var req models.CreateCohortAssignmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	assignment, err := h.service.CreateAssignment(r.Context(), userID, role, cohortID, req)
	if err != nil {
		respondCohortError(w, err, "failed to create assignment")
		return
	}
	RespondJSON(w, http.StatusCreated, assignment)
}

func (h *CohortHandler) ReviewEvaluation(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	role := GetRoleFromContext(r.Context())
	evaluationID := chi.URLParam(r, "evaluationId")
	var req models.ReviewEvaluationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	note, err := h.service.ReviewEvaluation(r.Context(), userID, role, evaluationID, req)
	if err != nil {
		respondCohortError(w, err, "failed to save review")
		return
	}
	RespondJSON(w, http.StatusOK, note)
}

func (h *CohortHandler) JoinCohort(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req models.JoinCohortRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cohort, err := h.service.JoinCohort(r.Context(), userID, req.JoinCode)
	if err != nil {
		respondCohortError(w, err, "failed to join cohort")
		return
	}
	RespondJSON(w, http.StatusOK, cohort)
}

func (h *CohortHandler) ListMyStudentCohorts(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	views, err := h.service.ListStudentCohorts(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load student cohorts")
		return
	}
	RespondJSON(w, http.StatusOK, map[string]any{"cohorts": views})
}
