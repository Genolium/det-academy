package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"det-academy-backend/internal/storage/blob"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type MediaHandler struct {
	catService         *service.CATService
	calibrationService *service.CalibrationService
	store              blob.Store
	limits             *service.LimitGuard
}

func NewMediaHandler(catService *service.CATService, uploadDir string) *MediaHandler {
	return &MediaHandler{
		catService: catService,
		store:      blob.NewFromEnv(uploadDir),
	}
}

func (h *MediaHandler) SetCalibrationService(cal *service.CalibrationService) {
	h.calibrationService = cal
}

// Store exposes the configured blob adapter so background workers (such as the
// evaluation queue) can localize remote objects without re-initializing storage.
func (h *MediaHandler) Store() blob.Store {
	return h.store
}

// UploadAudio handles audio file uploads from MediaRecorder for Speaking tasks.
// POST /api/v1/test/sessions/{id}/audio
// SetLimitGuard enables the IP/device quota for speaking audio uploads.
func (h *MediaHandler) SetLimitGuard(guard *service.LimitGuard) {
	h.limits = guard
}

func (h *MediaHandler) UploadAudio(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(UserIDKey).(string)
	if !ok || userID == "" {
		RespondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	sessionID := chi.URLParam(r, "id")
	if sessionID == "" {
		RespondError(w, http.StatusBadRequest, "Missing session ID")
		return
	}
	// Authorize before touching the filesystem. Otherwise an attacker can
	// fill the disk using someone else's or a non-existent session.
	if err := h.catService.VerifySessionOwner(r.Context(), sessionID, userID); err != nil {
		RespondError(w, http.StatusForbidden, "Session does not belong to user")
		return
	}
	// Count the upload before touching the filesystem: every audio response is
	// a speaking evaluation, the most expensive path in the product.
	limitConsumed := false
	var limitWindow time.Time
	if h.limits != nil {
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

	// 15MB limit on audio upload per TZ specification; spill payloads over 2MB to disk and clean up temp files.
	r.Body = http.MaxBytesReader(w, r.Body, 15<<20)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		RespondError(w, http.StatusBadRequest, "File size exceeds 15MB limit")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, fileHeader, err := r.FormFile("audio")
	if err != nil {
		RespondError(w, http.StatusBadRequest, "Missing 'audio' file field in multipart request")
		return
	}
	defer file.Close()

	questionID := r.FormValue("questionId")
	transcript := strings.TrimSpace(r.FormValue("transcript"))
	if len(transcript) > 32768 {
		RespondError(w, http.StatusBadRequest, "Transcript exceeds maximum length")
		return
	}
	var durationSec float64
	if durStr := strings.TrimSpace(r.FormValue("durationSec")); durStr != "" {
		d, err := strconv.ParseFloat(durStr, 64)
		if err != nil || math.IsNaN(d) || math.IsInf(d, 0) || d < 0 || d > 300 {
			RespondError(w, http.StatusBadRequest, "Invalid audio duration (maximum 300 seconds)")
			return
		}
		durationSec = d
	}

	header := make([]byte, 16)
	headerLen, readErr := io.ReadFull(file, header)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		RespondError(w, http.StatusBadRequest, "Failed to read uploaded audio file")
		return
	}
	header = header[:headerLen]
	if headerLen == 0 {
		RespondError(w, http.StatusBadRequest, "Uploaded audio file is empty (0 bytes)")
		return
	}
	// Derive canonical MIME type and extension directly from the sniffed audio
	// magic bytes rather than trusting or byte-slicing the client Content-Type header.
	contentType, ext, supported := detectAudioFormat(header)
	if !supported {
		RespondError(w, http.StatusBadRequest, "Unsupported or invalid audio file format")
		return
	}
	audioStream := io.MultiReader(bytes.NewReader(header), file)

	// Word-level clarity feedback computed in the browser. It is display-only
	// and must never influence the score; an invalid payload is ignored rather
	// than losing the learner's recording.
	pronunciation, pronunciationErr := service.ParsePronunciationReport(r.FormValue("pronunciation"), durationSec)
	if pronunciationErr != nil {
		log.Printf("[MediaHandler] ignoring invalid pronunciation report: %v", pronunciationErr)
		pronunciation = nil
	}

	_ = fileHeader

	assetID := uuid.New().String()
	// The public filename is derived only from a server-generated UUID. Never
	// build a filesystem path from sessionID/questionID supplied by a client.
	cleanFilename := assetID + ext
	targetPath, writtenBytes, err := h.store.Put(cleanFilename, audioStream)
	if err != nil {
		if errors.Is(err, os.ErrInvalid) {
			RespondError(w, http.StatusBadRequest, "Uploaded audio file is empty (0 bytes)")
			return
		}
		RespondError(w, http.StatusInternalServerError, "Failed to save audio file on server")
		return
	}

	audioURL := fmt.Sprintf("/api/v1/media/audio/%s", cleanFilename)

	asset := &models.MediaAsset{
		ID:          assetID,
		UserID:      userID,
		SessionID:   sessionID,
		QuestionID:  questionID,
		FileType:    contentType,
		FilePath:    targetPath,
		URL:         audioURL,
		FileSize:    writtenBytes,
		DurationSec: durationSec,
		CreatedAt:   time.Now().UTC(),
	}

	// Save media asset and evaluate speaking if questionId provided
	eval, err := h.catService.RecordAudioResponse(r.Context(), sessionID, userID, questionID, audioURL, transcript, durationSec, writtenBytes, asset, pronunciation)
	if err != nil {
		_ = h.store.Delete(targetPath)
		switch {
		case errors.Is(err, service.ErrQuestionAlreadyAnswered):
			RespondErrorCode(w, http.StatusConflict, "already_answered", err.Error())
		case errors.Is(err, service.ErrStageDeadlineExceeded), errors.Is(err, service.ErrItemDeadlineExceeded):
			RespondErrorCode(w, http.StatusGone, "deadline_exceeded", err.Error())
		case errors.Is(err, service.ErrQuestionNotIssued), errors.Is(err, service.ErrWrongStage):
			RespondErrorCode(w, http.StatusConflict, "question_not_available", err.Error())
		case errors.Is(err, service.ErrAudioNotSpeaking):
			RespondErrorCode(w, http.StatusBadRequest, "not_a_speaking_question", err.Error())
		case errors.Is(err, service.ErrSessionCompleted):
			RespondErrorCode(w, http.StatusConflict, "session_completed", err.Error())
		default:
			// Infrastructure failures are not the learner's fault and must not
			// be reported as a permanent 400 rejection.
			RespondErrorCode(w, http.StatusInternalServerError, "audio_save_failed", "Failed to save audio file on server")
		}
		return
	}

	limitConsumed = false
	RespondJSON(w, http.StatusCreated, map[string]interface{}{
		"asset":      asset,
		"url":        audioURL,
		"evaluation": eval,
	})
}

func normalizeMediaMIME(raw string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	switch mime {
	case "audio/webm", "video/webm":
		return "audio/webm"
	case "audio/ogg", "application/ogg":
		return "audio/ogg"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio/wav"
	case "audio/mp4", "audio/x-m4a", "audio/m4a", "video/mp4":
		return "audio/mp4"
	case "audio/mpeg", "audio/mp3":
		return "audio/mpeg"
	default:
		return "audio/webm"
	}
}

// ServeAudio streams the recorded student audio with HTTP Range support.
// The route is authenticated and ownership is checked against media_assets.
// GET /api/v1/media/audio/{filename}
func (h *MediaHandler) ServeAudio(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(UserIDKey).(string)
	if !ok || userID == "" {
		RespondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	filename := chi.URLParam(r, "filename")
	if filename == "" {
		RespondError(w, http.StatusBadRequest, "Missing filename")
		return
	}
	cleanFilename := filepath.Base(filename)
	assetID := strings.TrimSuffix(cleanFilename, filepath.Ext(cleanFilename))
	asset, err := h.catService.GetMediaAssetForUser(r.Context(), assetID, userID)
	if err != nil || asset == nil {
		RespondError(w, http.StatusNotFound, "Audio file not found")
		return
	}
	h.serveAudioFile(w, r, cleanFilename, asset.FilePath)
}

// ServeCalibrationAudio streams consented student audio to admins reviewing calibration items.
// GET /api/v1/admin/calibration/audio/{filename}
func (h *MediaHandler) ServeCalibrationAudio(w http.ResponseWriter, r *http.Request) {
	if h.calibrationService == nil {
		RespondError(w, http.StatusServiceUnavailable, "Calibration service unavailable")
		return
	}
	filename := chi.URLParam(r, "filename")
	if filename == "" {
		RespondError(w, http.StatusBadRequest, "Missing filename")
		return
	}
	cleanFilename := filepath.Base(filename)
	assetID := strings.TrimSuffix(cleanFilename, filepath.Ext(cleanFilename))
	asset, err := h.calibrationService.GetConsentedMediaAsset(r.Context(), assetID)
	if err != nil || asset == nil {
		RespondError(w, http.StatusNotFound, "Consented calibration audio not found")
		return
	}
	h.serveAudioFile(w, r, cleanFilename, asset.FilePath)
}

func (h *MediaHandler) serveAudioFile(w http.ResponseWriter, r *http.Request, cleanFilename, rawPath string) {
	if presigner, ok := h.store.(blob.PresignableStore); ok {
		signedURL, err := presigner.PresignGet(rawPath, 5*time.Minute)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "Failed to sign audio URL")
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		http.Redirect(w, r, signedURL, http.StatusTemporaryRedirect)
		return
	}

	root := filepath.Clean(h.store.Root())
	filePath := filepath.Clean(rawPath)
	if !strings.HasPrefix(filePath, root+string(os.PathSeparator)) {
		RespondError(w, http.StatusNotFound, "Audio file not found")
		return
	}
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		RespondError(w, http.StatusNotFound, "Audio file not found")
		return
	}

	ext := strings.ToLower(filepath.Ext(cleanFilename))
	switch ext {
	case ".webm":
		w.Header().Set("Content-Type", "audio/webm")
	case ".wav":
		w.Header().Set("Content-Type", "audio/wav")
	case ".ogg":
		w.Header().Set("Content-Type", "audio/ogg")
	case ".m4a":
		w.Header().Set("Content-Type", "audio/mp4")
	case ".mp3":
		w.Header().Set("Content-Type", "audio/mpeg")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, no-store")

	http.ServeFile(w, r, filePath)
}

func minF(a, b float64) float64 {
	return math.Min(a, b)
}

func detectAudioFormat(header []byte) (mime string, ext string, ok bool) {
	if len(header) >= 4 && header[0] == 0x1A && header[1] == 0x45 && header[2] == 0xDF && header[3] == 0xA3 {
		return "audio/webm", ".webm", true // WebM / EBML
	}
	if len(header) >= 4 && string(header[:4]) == "OggS" {
		return "audio/ogg", ".ogg", true // Ogg / OggOpus
	}
	if len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WAVE" {
		return "audio/wav", ".wav", true // WAV
	}
	if len(header) >= 8 && string(header[4:8]) == "ftyp" {
		return "audio/mp4", ".m4a", true // MP4 / M4A container
	}
	if len(header) >= 3 && string(header[:3]) == "ID3" {
		return "audio/mpeg", ".mp3", true // MP3 with ID3 tag
	}
	if len(header) >= 2 && header[0] == 0xFF && (header[1]&0xE0) == 0xE0 {
		return "audio/mpeg", ".mp3", true // MPEG ADTS / MP3 frame sync
	}
	return "", "", false
}

func isSupportedAudioHeader(header []byte) bool {
	_, _, ok := detectAudioFormat(header)
	return ok
}

// DeleteSessionAudio removes the audio recordings of an attempt. The rows are
// deleted first; files are removed only when they live inside the upload
// directory, so a corrupt path can never delete an unrelated file.
func (h *MediaHandler) DeleteSessionAudio(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(UserIDKey).(string)
	if !ok || userID == "" {
		RespondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		RespondError(w, http.StatusBadRequest, "session id is required")
		return
	}

	paths, err := h.catService.DeleteSessionAudioAssets(r.Context(), sessionID, userID)
	if err != nil {
		if errors.Is(err, service.ErrSessionNotCompleted) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		RespondError(w, http.StatusForbidden, "Session does not belong to user")
		return
	}

	root := filepath.Clean(h.store.Root())
	deletedFiles := 0
	if _, isPresign := h.store.(blob.PresignableStore); isPresign {
		for _, path := range paths {
			if path != "" {
				if err := h.store.Delete(path); err == nil {
					deletedFiles++
				}
			}
		}
	} else {
		for _, path := range paths {
			clean := filepath.Clean(path)
			if !strings.HasPrefix(clean, root+string(os.PathSeparator)) {
				continue
			}
			if err := os.Remove(clean); err == nil {
				deletedFiles++
			}
		}
	}

	RespondJSON(w, http.StatusOK, map[string]int{
		"deletedAssets": len(paths),
		"deletedFiles":  deletedFiles,
	})
}
