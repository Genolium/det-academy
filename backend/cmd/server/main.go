package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"det-academy-backend/internal/ai"
	"det-academy-backend/internal/config"
	"det-academy-backend/internal/email"
	"det-academy-backend/internal/handlers"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/observability"
	"det-academy-backend/internal/repository"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/repository/postgres"
	"det-academy-backend/internal/service"
	"det-academy-backend/internal/service/recommender"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
)

// runMigrationsCommand applies every pending migration and reports the result.
func runMigrationsCommand() error {
	cfg := config.Load()
	store, err := postgres.New(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer store.Close()

	migrationsDir := postgres.MigrationsDir()
	if migrationsDir == "" {
		return fmt.Errorf("no migrations directory found; set MIGRATIONS_DIR")
	}
	if err := store.RunMigrations(migrationsDir); err != nil {
		return err
	}
	log.Printf("[Migrations] applied from %s", migrationsDir)
	return nil
}

func main() {
	// "migrate" applies the pending migrations and exits. It allows the
	// deployment script to run migrations explicitly instead of relying on
	// the start-up hook.
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrationsCommand(); err != nil {
			log.Fatalf("[Migrations] %v", err)
		}
		return
	}

	cfg := config.Load()
	log.Printf("Starting DET Academy Backend Server on port %s...", cfg.Port)
	if err := observability.Init(os.Getenv("SENTRY_DSN"), cfg.Env, os.Getenv("SENTRY_RELEASE")); err != nil {
		log.Printf("[Sentry] disabled: %v", err)
	}
	defer observability.Flush(2 * time.Second)

	// Initialize Storage: Try Postgres, fallback to Memory (strictly disallow fallback in production)
	var store repository.Storage
	// schemaErr records a failed migration. The API keeps serving the schema it
	// already has, but /ready reports the failure so a deployment cannot pass
	// silently with a broken schema.
	var schemaErr error
	pgStore, err := postgres.New(cfg.DatabaseURL)
	if err != nil {
		if cfg.Env == "production" || os.Getenv("ENV") == "production" || os.Getenv("NODE_ENV") == "production" {
			log.Fatalf("[Storage FATAL] PostgreSQL connection failed in production mode, aborting: %v", err)
		}
		if os.Getenv("ALLOW_MEMORY_STORAGE") != "true" {
			log.Fatalf("[Storage FATAL] PostgreSQL is unavailable and ALLOW_MEMORY_STORAGE is not enabled: %v", err)
		}
		log.Printf("[Storage] PostgreSQL not reachable: %v", err)
		log.Printf("[Storage] Explicit in-memory storage enabled by ALLOW_MEMORY_STORAGE=true")
		store = memory.New()
	} else {
		log.Println("[Storage] Connected to PostgreSQL successfully")
		if os.Getenv("RUN_MIGRATIONS") != "false" {
			migrationsDir := postgres.MigrationsDir()
			if migrationsDir == "" {
				log.Printf("[Migrations] no migrations directory found; set MIGRATIONS_DIR to enable automatic migrations")
			} else if err := pgStore.RunMigrations(migrationsDir); err != nil {
				log.Printf("[Migrations] failed: %v", err)
				if cfg.Env == "production" || os.Getenv("ENV") == "production" || os.Getenv("NODE_ENV") == "production" {
					log.Fatalf("[Migrations FATAL] refusing to serve with an incomplete schema: %v", err)
				}
				schemaErr = err
			} else {
				log.Printf("[Migrations] applied from %s", migrationsDir)
			}
		}
		store = pgStore
	}
	defer store.Close()

	// Initialize Services
	authService := service.NewAuthService(store.Users(), cfg.JWTSecret, store.OAuthTransactions())
	authService.SetRefreshTokenRepo(store.RefreshTokens())
	if err := authService.EnsureBootstrapAdmin(
		context.Background(),
		os.Getenv("BOOTSTRAP_ADMIN_EMAIL"),
		os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
		os.Getenv("BOOTSTRAP_ADMIN_NAME"),
	); err != nil {
		log.Printf("[Bootstrap] Failed to create bootstrap admin: %v", err)
	}
	theoryService := service.NewTheoryService(store.Theory(), store.Study())
	catService := service.NewCATService(
		store.Sessions(),
		store.Questions(),
		store.Theory(),
		store.Certificates(),
		theoryService,
		store.Study(),
	)
	certService := service.NewCertificateService(
		store.Certificates(),
		store.Sessions(),
		store.Theory(),
	)
	bannerService := service.NewBannerService(store.Banners())
	institutionService := service.NewInstitutionService(store.Institutions())
	adminService := service.NewAdminService(
		store.Users(),
		store.Sessions(),
		store.Questions(),
		store.Certificates(),
		store.Banners(),
		store.Institutions(),
	)
	analyticsService := service.NewAnalyticsService(store.Analytics())
	aiProvider := ai.NewFromEnv()
	if aiProvider != nil {
		// Every provider call is recorded for the admin cost dashboard.
		aiStore := store.Study()
		aiProvider.Usage = func(event ai.UsageEvent) {
			recordCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = aiStore.RecordAIUsage(recordCtx, &models.AIUsageEvent{
				ID:               uuid.NewString(),
				Kind:             event.Kind,
				Model:            event.Model,
				PromptTokens:     event.PromptTokens,
				CompletionTokens: event.CompletionTokens,
			})
		}
	}
	// Speech recognition is independent from the chat model: SpeechKit and the
	// OpenAI-compatible transcription endpoint are selected by AI_STT_PROVIDER.
	transcriber := ai.NewTranscriberFromEnv()
	if transcriber != nil {
		log.Printf("[AI] speech recognition: %s", transcriber.Name())
		if sk, ok := transcriber.(*ai.SpeechKitTranscriber); ok {
			aiStore := store.Study()
			sk.OnUsage = func(chunks int) {
				recordCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = aiStore.RecordAIUsage(recordCtx, &models.AIUsageEvent{
					ID:           uuid.NewString(),
					Kind:         "stt",
					Model:        "yandex-speechkit",
					PromptTokens: chunks,
				})
			}
		}
	}
	mediaUploadDir := os.Getenv("MEDIA_UPLOAD_DIR")
	if mediaUploadDir == "" {
		mediaUploadDir = "data/media/audio"
	}
	mediaHandler := handlers.NewMediaHandler(catService, mediaUploadDir)

	evaluationQueue := service.NewEvaluationQueue(store.Sessions(), store.Questions(), transcriber, aiProvider)
	evaluationQueue.SetBlobStore(mediaHandler.Store())
	catService.SetEvaluationQueue(evaluationQueue)
	queueCtx, queueCancel := context.WithCancel(context.Background())
	defer queueCancel()
	var bgWG sync.WaitGroup
	bgWG.Add(3)
	go func() {
		defer bgWG.Done()
		evaluationQueue.Run(queueCtx)
	}()

	studyService := service.NewStudyService(store, theoryService, catService)
	if aiProvider != nil {
		studyService.SetAIProvider(aiProvider)
	}
	digestService := service.NewDigestService(store, studyService, email.NewFromEnv())
	go func() {
		defer bgWG.Done()
		digestService.Run(queueCtx)
	}()
	go func() {
		defer bgWG.Done()
		service.RunJanitor(queueCtx, store)
	}()
	vocabularyService := service.NewVocabularyService(store.Vocabulary())

	// IP/device daily quotas for the expensive endpoints. The per-user
	// allowances stay in the service layer; this guard adds independent
	// counters so a second account or a cleared cookie does not reset them.
	limitGuard := service.NewLimitGuard(store.Limits(), cfg.JWTSecret)
	handlers.ConfigureRateLimitStore(store.Limits())
	handlers.ConfigureTrustedProxies(cfg.TrustedProxyCIDRs)
	handlers.ConfigureWebSocketOrigins(cfg.AllowedOrigins, cfg.IsProduction())
	service.ConfigureAllowedOrigins(cfg.AllowedOrigins, cfg.IsProduction())
	service.ConfigureUnsubscribeSecret(cfg.DigestUnsubscribeSecret)

	// Initialize Handlers
	authHandler := handlers.NewAuthHandler(authService, cfg.IsProduction())
	theoryHandler := handlers.NewTheoryHandler(theoryService)
	testHandler := handlers.NewTestHandler(catService)
	certHandler := handlers.NewCertificateHandler(certService)
	bannerHandler := handlers.NewBannerHandler(bannerService)
	institutionHandler := handlers.NewInstitutionHandler(institutionService)
	adminHandler := handlers.NewAdminHandler(adminService, authService)
	calibrationService := service.NewCalibrationService(store.Calibration())
	adminHandler.SetCalibrationService(calibrationService)
	digestHandler := handlers.NewDigestHandler(digestService)
	analyticsHandler := handlers.NewAnalyticsHandler(analyticsService)
	studyHandler := handlers.NewStudyHandler(studyService)
	emailHandler := handlers.NewEmailHandler(store.Users())
	consentHandler := handlers.NewConsentHandler(store.Users())
	vocabularyHandler := handlers.NewVocabularyHandler(vocabularyService)
	cohortService := service.NewCohortService(store)
	cohortHandler := handlers.NewCohortHandler(cohortService)
	recommenderService := recommender.NewService(store, os.Getenv("RECOMMENDER_HTTP_URL"))
	recommendationHandler := handlers.NewRecommendationHandler(recommenderService)

	mediaHandler.SetCalibrationService(calibrationService)

	// Text-to-speech: generated audio is cached forever under the persistent
	// media volume and served with immutable headers.
	ttsProvider := ai.NewTTSFromEnv()
	if ttsProvider != nil {
		log.Printf("[AI] speech synthesis: %s", ttsProvider.Name())
	}
	ttsHandler := handlers.NewTTSHandler(ttsProvider, filepath.Join(mediaUploadDir, "tts"))
	// Only paid cache misses reach this hook, so the admin counter reflects
	// real synthesis cost rather than lesson audio plays.
	ttsHandler.OnSynthesis = func(provider string) {
		if provider == "" {
			provider = "tts"
		}
		recordCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = store.Study().RecordAIUsage(recordCtx, &models.AIUsageEvent{
			ID:    uuid.NewString(),
			Kind:  "tts",
			Model: provider,
		})
	}

	arenaHub := handlers.NewArenaHub()
	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		arenaHub.RunWithContext(queueCtx)
	}()
	arenaHandler := handlers.NewArenaHandler(arenaHub, store.Users(), store.Sessions())

	authHandler.SetLimitGuard(limitGuard)
	testHandler.SetLimitGuard(limitGuard)
	studyHandler.SetLimitGuard(limitGuard)
	mediaHandler.SetLimitGuard(limitGuard)

	// Router setup
	r := chi.NewRouter()

	// Global Middlewares
	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.Recoverer)
	r.Use(observability.Middleware)
	r.Use(handlers.MetricsMiddleware)
	r.Use(handlers.ClientIdentityMiddleware(limitGuard))
	r.Use(handlers.BodySizeLimitMiddleware(1<<20, 16<<20))
	r.Use(func(next http.Handler) http.Handler {
		withTimeout := chiMiddleware.Timeout(60 * time.Second)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || strings.HasSuffix(req.URL.Path, "/arena/ws") {
				next.ServeHTTP(w, req)
				return
			}
			withTimeout.ServeHTTP(w, req)
		})
	})

	// CORS configuration: Allow explicit trusted origins with credentials
	r.Use(handlers.OriginGuardMiddleware(cfg.AllowedOrigins))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "X-Device-Id"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Base root
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		handlers.RespondJSON(w, http.StatusOK, map[string]interface{}{
			"service": "DET Academy Backend",
			"status":  "running",
			"version": "1.0-mvp",
			"time":    time.Now().UTC(),
		})
	})

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(handlers.CSRFMiddleware())

		// Health check
		r.Get("/health", handlers.HealthHandler(schemaErr))
		r.Get("/ready", handlers.ReadinessHandler(store.Ping, schemaErr))

		// Auth routes
		r.Get("/metrics", handlers.MetricsHandler)
		r.With(handlers.RateLimitMiddleware(120, time.Minute)).Get("/tts", ttsHandler.ServeHTTP)
		r.With(handlers.RateLimitMiddleware(30, time.Minute)).Post("/client-errors", handlers.ClientError)

		r.Route("/auth", func(r chi.Router) {
			r.Use(handlers.RateLimitMiddleware(60, time.Minute))
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ctx := service.WithRefreshClientMetadata(r.Context(), r.UserAgent(), service.MaskIPPrefix(handlers.RequestIP(r)))
					next.ServeHTTP(w, r.WithContext(ctx))
				})
			})
			r.Post("/register", authHandler.Register)
			r.Post("/login", authHandler.Login)
			r.With(handlers.OptionalAuthMiddleware(authService)).Post("/logout", authHandler.Logout)
			r.Post("/oauth", authHandler.OAuthLogin)
			r.With(handlers.OptionalAuthMiddleware(authService)).Post("/oauth/start", authHandler.StartOAuth)
			r.Post("/verify-email", authHandler.VerifyEmail)
			r.Post("/resend-verification-by-email", authHandler.ResendVerificationByEmail)
			r.Post("/forgot-password", authHandler.ForgotPassword)
			r.Post("/reset-password", authHandler.ResetPassword)
			r.Post("/refresh", authHandler.Refresh)

			// Protected auth endpoints
			r.With(handlers.AuthMiddleware(authService)).Get("/me", authHandler.Me)
			r.With(handlers.AuthMiddleware(authService)).Patch("/profile", authHandler.UpdateProfile)
			r.With(handlers.AuthMiddleware(authService)).Get("/providers", authHandler.GetLinkedProviders)
			r.With(handlers.AuthMiddleware(authService)).Post("/resend-verification", authHandler.ResendVerification)
			r.With(handlers.AuthMiddleware(authService)).Post("/providers/link", authHandler.LinkProvider)
			r.With(handlers.AuthMiddleware(authService)).Delete("/providers/{provider}", authHandler.UnlinkProvider)
			r.With(handlers.AuthMiddleware(authService)).Post("/password", authHandler.SetPassword)
		})

		// Public unsubscribe confirmation (GET) and mutation (POST) embedded in weekly digest.
		r.With(handlers.RateLimitMiddleware(30, time.Minute)).Get("/email/unsubscribe", emailHandler.Unsubscribe)
		r.With(handlers.RateLimitMiddleware(30, time.Minute)).Post("/email/unsubscribe", emailHandler.Unsubscribe)

		// User Study Plan, Error Notebook, SRS, and Skill Analytics
		r.Route("/user", func(r chi.Router) {
			r.Use(handlers.AuthMiddleware(authService))
			r.Get("/research-consent", consentHandler.Get)
			r.Patch("/research-consent", consentHandler.Update)
			r.Get("/email-preferences", emailHandler.GetPreferences)
			r.Patch("/email-preferences", emailHandler.UpdatePreferences)
			r.Get("/goals", studyHandler.GetGoals)
			r.Put("/goals", studyHandler.UpdateGoals)
			r.Get("/plan", studyHandler.GetStudyPlan)
			r.Get("/plan/weekly", studyHandler.GetWeeklyStudyPlan)
			r.Get("/report/weekly", studyHandler.GetWeeklyReport)
			r.Post("/plan/tasks/{id}/complete", studyHandler.CompletePlanTask)
			r.Get("/recommendations", recommendationHandler.GetRecommendations)
			r.Get("/recommendations/history", recommendationHandler.GetRecommendationHistory)
			r.Post("/recommendations/click", recommendationHandler.RecordRecommendationClick)
			r.Post("/recommendations/outcome", recommendationHandler.RecordRecommendationOutcome)
			r.Get("/analytics/skills", studyHandler.GetSkillAnalytics)
			r.Get("/errors", studyHandler.GetErrors)
			r.Post("/errors", studyHandler.SaveError)
			r.With(handlers.RateLimitMiddleware(15, time.Minute)).Post("/errors/tutor", studyHandler.GenerateErrorTutor)
			r.Post("/errors/{id}/recall", studyHandler.RecallError)
			r.Delete("/errors/{id}", studyHandler.DeleteError)
			r.Get("/streak", studyHandler.GetStreak)
			r.Get("/dashboard", studyHandler.GetDashboard)
			r.Post("/activity", studyHandler.RecordActivity)
			r.Get("/srs", studyHandler.GetSRSState)
			r.Post("/srs/review", studyHandler.ReviewSRSCard)

			// Practice, Typing, and Mastery events
			r.Get("/practice/adaptive", studyHandler.GetAdaptivePractice)
			r.Get("/practice/assignment", studyHandler.GetPracticeAssignment)
			r.Post("/practice/attempts", studyHandler.RecordPracticeAttempt)
			r.Post("/typing/attempts", studyHandler.RecordTypingAttempt)
			r.Get("/typing/history", studyHandler.GetTypingHistory)
			r.Get("/mastery", studyHandler.GetSkillMastery)

			// Speaking/Writing Coach: attempt comparison, repeatable errors
			// and audio deletion for the student's own recordings.
			r.Get("/xp", studyHandler.GetXPProfile)
			r.Get("/limits", studyHandler.GetDailyLimits)
			r.Get("/placement", studyHandler.GetPlacement)
			r.Get("/coach/{sessionId}", studyHandler.GetCoachReport)
			r.Post("/coach/{sessionId}/errors", studyHandler.SaveCoachErrors)
			r.Delete("/coach/{sessionId}/audio", mediaHandler.DeleteSessionAudio)
			r.Get("/sessions", authHandler.ListActiveSessions)
			r.Delete("/sessions/{id}", authHandler.RevokeActiveSession)
			r.With(handlers.RateLimitMiddleware(10, time.Minute)).Get("/export", studyHandler.ExportMyData)
			r.Delete("/account", authHandler.DeleteMyAccount)
			r.Get("/shortlist", studyHandler.GetShortlist)
			r.Put("/shortlist", studyHandler.SaveShortlistItem)
			r.Delete("/shortlist/{id}", studyHandler.DeleteShortlistItem)
			r.Get("/cohorts", cohortHandler.ListMyStudentCohorts)
			r.With(handlers.RateLimitMiddleware(20, time.Minute)).Post("/cohorts/join", cohortHandler.JoinCohort)
		})

		// Teacher & School Cohort Portal (Free & open for all educators)
		r.Route("/teacher", func(r chi.Router) {
			r.Use(handlers.AuthMiddleware(authService))
			r.Get("/cohorts", cohortHandler.ListTeacherCohorts)
			r.Post("/cohorts", cohortHandler.CreateCohort)
			r.Get("/cohorts/{id}", cohortHandler.GetCohortWorkspace)
			r.Post("/cohorts/{id}/assignments", cohortHandler.CreateAssignment)
			r.Post("/evaluations/{evaluationId}/review", cohortHandler.ReviewEvaluation)
		})

		// Theory routes (Strictly authenticated progress)
		r.Route("/theory", func(r chi.Router) {
			r.Get("/catalog", theoryHandler.GetCatalog)
			r.Get("/lessons", theoryHandler.GetLessons)
			r.With(handlers.AuthMiddleware(authService)).Get("/progress", theoryHandler.GetProgress)
			r.With(handlers.AuthMiddleware(authService)).Post("/toggle", theoryHandler.ToggleCompletion)
		})

		// Test and CAT routes (Strictly authenticated sessions)
		r.Route("/test", func(r chi.Router) {
			r.With(handlers.AuthMiddleware(authService)).Get("/questions", testHandler.GetQuestions)

			// Session routes strictly require authentication
			r.Group(func(r chi.Router) {
				r.Use(handlers.AuthMiddleware(authService))
				r.With(handlers.RateLimitMiddleware(20, time.Minute)).Post("/sessions", testHandler.StartSession)
				r.Get("/sessions/me", testHandler.GetMySessions)
				r.Get("/sessions/{id}", testHandler.GetSession)
				r.With(handlers.RateLimitMiddleware(120, time.Minute)).Post("/sessions/{id}/respond", testHandler.RecordResponse)
				r.Post("/sessions/{id}/stage-complete", testHandler.CompleteStage)
				r.Post("/sessions/{id}/complete", testHandler.CompleteSession)
				r.With(handlers.RateLimitMiddleware(20, time.Minute)).Post("/sessions/{id}/audio", mediaHandler.UploadAudio)
				r.Get("/sessions/{id}/evaluations", testHandler.GetSessionEvaluations)
				r.Get("/sessions/{id}/review", testHandler.GetSessionReview)
			})
		})

		// Media serving routes (Audio and uploaded responses)
		r.With(handlers.AuthMiddleware(authService)).Get("/media/audio/{filename}", mediaHandler.ServeAudio)

		// Certificates routes (Public verification and retrieval)
		r.Route("/certificates", func(r chi.Router) {
			r.With(handlers.RateLimitMiddleware(60, time.Minute)).Get("/{id}", certHandler.GetByID)
			r.With(handlers.AuthMiddleware(authService)).Post("/", certHandler.IssueCertificate)
			r.With(handlers.AuthMiddleware(authService)).Get("/user/me", certHandler.GetMyCertificates)
		})

		// Multiplayer Arena WebSocket & Leaderboard
		r.With(handlers.RateLimitMiddleware(20, time.Minute), handlers.AuthMiddleware(authService)).Get("/arena/ws", arenaHandler.HandleWebSocket)
		r.Get("/arena/leaderboard", arenaHandler.GetLeaderboard)

		// Ad Banners routes
		r.Route("/banners", func(r chi.Router) {
			r.Get("/", bannerHandler.GetBanners)
			r.With(handlers.RateLimitMiddleware(30, time.Minute)).Post("/{id}/click", bannerHandler.RecordClick)
		})

		// Universities & Institutions accepting DET
		r.Get("/vocabulary", vocabularyHandler.List)

		r.Route("/institutions", func(r chi.Router) {
			r.Get("/", institutionHandler.List)
			r.Get("/{id}", institutionHandler.GetByID)
			r.With(handlers.AdminMiddleware(authService)).Post("/", institutionHandler.Create)
			r.With(handlers.AdminMiddleware(authService)).Delete("/{id}", institutionHandler.Delete)
		})

		// Admin & CRM routes (Strictly admin privileged)
		r.Route("/admin", func(r chi.Router) {
			r.Use(handlers.AdminMiddleware(authService))
			r.Get("/stats", adminHandler.GetStats)
			r.Route("/analytics", func(r chi.Router) {
				r.Get("/overview", analyticsHandler.Overview)
				r.Get("/timeseries", analyticsHandler.Timeseries)
				r.Get("/features", analyticsHandler.Features)
				r.Get("/retention", analyticsHandler.Retention)
				r.Get("/recommender-ab", recommendationHandler.GetRecommenderABSummary)
			})
			r.Get("/ai-usage", studyHandler.GetAIUsage)
			r.Post("/digest/send", digestHandler.SendWeekly)
			r.Get("/users", adminHandler.ListUsers)
			r.Patch("/users/{id}/role", adminHandler.UpdateUserRole)
			r.Delete("/users/{id}", adminHandler.DeleteUser)
			r.Get("/sessions", adminHandler.ListSessions)
			r.Get("/questions", adminHandler.ListQuestions)
			r.Post("/questions", adminHandler.CreateQuestion)
			r.Delete("/questions/{id}", adminHandler.DeleteQuestion)
			r.Get("/vocabulary", vocabularyHandler.ListAll)
			r.Put("/vocabulary/{id}/status", vocabularyHandler.UpdateStatus)
			r.Get("/banners", adminHandler.ListBanners)
			r.Post("/banners", adminHandler.CreateBanner)
			r.Put("/banners/{id}", adminHandler.UpdateBanner)
			r.Delete("/banners/{id}", adminHandler.DeleteBanner)
			r.Route("/calibration", func(r chi.Router) {
				r.Get("/queue", adminHandler.GetCalibrationQueue)
				r.Post("/reviews", adminHandler.SubmitCalibrationReview)
				r.Get("/report", adminHandler.GetCalibrationReport)
				r.Get("/audio/{filename}", mediaHandler.ServeCalibrationAudio)
			})
		})
	})

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       90 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Server runner in background
	go func() {
		log.Printf("Server listening on http://0.0.0.0:%s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server ListenAndServe error: %v", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	queueCancel()
	bgDone := make(chan struct{})
	go func() {
		bgWG.Wait()
		close(bgDone)
	}()
	select {
	case <-bgDone:
	case <-time.After(5 * time.Second):
		log.Println("Background workers did not drain within 5s timeout")
	}

	log.Println("Server exiting properly.")
}
