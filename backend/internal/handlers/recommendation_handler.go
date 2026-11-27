package handlers

import (
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service/recommender"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
)

type RecommendationHandler struct {
	service *recommender.Service
}

func NewRecommendationHandler(svc *recommender.Service) *RecommendationHandler {
	return &RecommendationHandler{service: svc}
}

// GetRecommendations serves GET /api/v1/user/recommendations?limit=10&mode=auto|baseline
func (h *RecommendationHandler) GetRecommendations(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	limit := recommender.DefaultLimit
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	mode := r.URL.Query().Get("mode")

	res, err := h.service.Recommend(r.Context(), userID, limit, mode)
	if err != nil {
		log.Printf("[Recommender] recommend error for user %s: %v", userID, err)
		RespondError(w, http.StatusInternalServerError, "failed to generate exercise recommendations")
		return
	}
	RespondJSON(w, http.StatusOK, res)
}

// GetRecommendationHistory serves GET /api/v1/user/recommendations/history?limit=20
func (h *RecommendationHandler) GetRecommendationHistory(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	limit := 20
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed <= 50 {
			limit = parsed
		}
	}

	logs, err := h.service.ListHistory(r.Context(), userID, limit)
	if err != nil {
		log.Printf("[Recommender] history error for user %s: %v", userID, err)
		RespondError(w, http.StatusInternalServerError, "failed to load recommendation history")
		return
	}
	if logs == nil {
		logs = []models.RecommendationLog{}
	}
	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"items": logs,
	})
}

// RecordRecommendationOutcome serves POST /api/v1/user/recommendations/outcome
func (h *RecommendationHandler) RecordRecommendationOutcome(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}

	var req models.RecommendationOutcomeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.service.RecordOutcome(r.Context(), userID, req); err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}
