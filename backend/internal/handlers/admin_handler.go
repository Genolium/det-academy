package handlers

import (
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

type AdminHandler struct {
	adminService       *service.AdminService
	authService        *service.AuthService
	calibrationService *service.CalibrationService
}

func NewAdminHandler(adminService *service.AdminService, authService *service.AuthService) *AdminHandler {
	return &AdminHandler{
		adminService: adminService,
		authService:  authService,
	}
}

func (h *AdminHandler) SetCalibrationService(cal *service.CalibrationService) {
	h.calibrationService = cal
}

func (h *AdminHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.adminService.GetStats(r.Context())
	if err != nil {
		log.Printf("[Admin] get stats error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load stats")
		return
	}
	RespondJSON(w, http.StatusOK, stats)
}

func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	pageStr := r.URL.Query().Get("page")
	limitStr := r.URL.Query().Get("limit")
	search := r.URL.Query().Get("search")
	role := r.URL.Query().Get("role")

	page := 1
	limit := 50
	if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
		page = p
		if page > 10000 {
			page = 10000
		}
	}
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
		if limit > 100 {
			limit = 100
		}
	}

	users, total, err := h.authService.ListUsers(r.Context(), page, limit, search, role)
	if err != nil {
		log.Printf("[Admin] list users error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load users")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"users": users,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

func (h *AdminHandler) UpdateUserRole(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		RespondError(w, http.StatusBadRequest, "user id is required")
		return
	}

	var req models.UpdateUserRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	claims := GetUserClaimsFromContext(r.Context())
	actorRole := ""
	if claims != nil {
		actorRole = claims.Role
	}
	if err := h.authService.UpdateUserRoleAs(r.Context(), GetUserIDFromContext(r.Context()), actorRole, id, req.Role); err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.authService.AuditAdminAction(r.Context(), GetUserIDFromContext(r.Context()), "user.role", id, RequestIP(r))

	RespondJSON(w, http.StatusOK, map[string]string{"status": "updated", "role": req.Role})
}

func (h *AdminHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		RespondError(w, http.StatusBadRequest, "user id is required")
		return
	}

	claims := GetUserClaimsFromContext(r.Context())
	actorRole := ""
	if claims != nil {
		actorRole = claims.Role
	}
	if err := h.authService.DeleteUserAs(r.Context(), GetUserIDFromContext(r.Context()), actorRole, id); err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.authService.AuditAdminAction(r.Context(), GetUserIDFromContext(r.Context()), "user.delete", id, RequestIP(r))

	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *AdminHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
		if limit > 100 {
			limit = 100
		}
	}

	sessions, err := h.adminService.ListRecentSessions(r.Context(), limit)
	if err != nil {
		log.Printf("[Admin] list sessions error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load sessions")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"sessions": sessions,
		"total":    len(sessions),
	})
}

func (h *AdminHandler) ListQuestions(w http.ResponseWriter, r *http.Request) {
	questions, err := h.adminService.ListQuestions(r.Context())
	if err != nil {
		log.Printf("[Admin] list questions error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load questions")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"questions": questions,
		"total":     len(questions),
	})
}

func (h *AdminHandler) CreateQuestion(w http.ResponseWriter, r *http.Request) {
	var req models.CreateQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	q, err := h.adminService.CreateQuestion(r.Context(), req)
	if err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}

	RespondJSON(w, http.StatusCreated, q)
}

func (h *AdminHandler) DeleteQuestion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		RespondError(w, http.StatusBadRequest, "question id is required")
		return
	}

	if err := h.adminService.DeleteQuestion(r.Context(), id); err != nil {
		log.Printf("[Admin] delete question error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to delete question")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *AdminHandler) ListBanners(w http.ResponseWriter, r *http.Request) {
	banners, err := h.adminService.ListBanners(r.Context())
	if err != nil {
		log.Printf("[Admin] list banners error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to load banners")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"banners": banners,
		"total":   len(banners),
	})
}

func (h *AdminHandler) CreateBanner(w http.ResponseWriter, r *http.Request) {
	var req models.CreateBannerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	b, err := h.adminService.CreateBanner(r.Context(), req)
	if err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}

	RespondJSON(w, http.StatusCreated, b)
}

func (h *AdminHandler) UpdateBanner(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		RespondError(w, http.StatusBadRequest, "banner id is required")
		return
	}

	var b models.AdBanner
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	b.ID = id

	if err := h.adminService.UpdateBanner(r.Context(), &b); err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}

	RespondJSON(w, http.StatusOK, b)
}

func (h *AdminHandler) DeleteBanner(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		RespondError(w, http.StatusBadRequest, "banner id is required")
		return
	}

	if err := h.adminService.DeleteBanner(r.Context(), id); err != nil {
		log.Printf("[Admin] delete banner error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to delete banner")
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *AdminHandler) GetCalibrationQueue(w http.ResponseWriter, r *http.Request) {
	if h.calibrationService == nil {
		RespondError(w, http.StatusServiceUnavailable, "calibration service unavailable")
		return
	}
	skill := r.URL.Query().Get("skill")
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		limit = l
		if limit > 100 {
			limit = 100
		}
	}
	reviewerID := GetUserIDFromContext(r.Context())
	items, err := h.calibrationService.ListQueue(r.Context(), skill, reviewerID, limit)
	if err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"items": items,
		"total": len(items),
	})
}

func (h *AdminHandler) SubmitCalibrationReview(w http.ResponseWriter, r *http.Request) {
	if h.calibrationService == nil {
		RespondError(w, http.StatusServiceUnavailable, "calibration service unavailable")
		return
	}
	var req models.SubmitCalibrationReviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	reviewerID := GetUserIDFromContext(r.Context())
	review, err := h.calibrationService.SubmitReview(r.Context(), reviewerID, req)
	if err != nil {
		RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.authService.AuditAdminAction(r.Context(), reviewerID, "calibration.review", req.EvaluationID, RequestIP(r))
	RespondJSON(w, http.StatusOK, review)
}

func (h *AdminHandler) GetCalibrationReport(w http.ResponseWriter, r *http.Request) {
	if h.calibrationService == nil {
		RespondError(w, http.StatusServiceUnavailable, "calibration service unavailable")
		return
	}
	report, err := h.calibrationService.GetReport(r.Context())
	if err != nil {
		log.Printf("[Admin] calibration report error: %v", err)
		RespondError(w, http.StatusInternalServerError, "failed to compute calibration report")
		return
	}
	RespondJSON(w, http.StatusOK, report)
}
