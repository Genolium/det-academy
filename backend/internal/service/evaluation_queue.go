package service

import (
	"context"
	"sync/atomic"

	"det-academy-backend/internal/ai"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"det-academy-backend/internal/storage/blob"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var ErrEvaluationPending = errors.New("evaluation is still pending")

var (
	evalQueued       atomic.Int64
	evalProcessing   atomic.Int64
	evalRetryable    atomic.Int64
	evalFailed       atomic.Int64
	evalOldestAgeSec atomic.Int64
)

func EvaluationQueueMetrics() (queued, processing, retryable, failed, oldestAgeSec int64) {
	return evalQueued.Load(), evalProcessing.Load(), evalRetryable.Load(), evalFailed.Load(), evalOldestAgeSec.Load()
}

type EvaluationQueue struct {
	sessionRepo           repository.TestSessionRepository
	questionRepo          repository.QuestionRepository
	evaluator             *Evaluator
	transcriber           ai.Transcriber
	provider              ai.Provider
	blobStore             blob.Store
	allowClientTranscript bool
	requireNeural         bool
}

// SetBlobStore attaches the media object store so S3-backed audio keys can be
// materialized to a bounded temporary file before STT and acoustic analysis.
func (q *EvaluationQueue) SetBlobStore(store blob.Store) {
	q.blobStore = store
}

func (q *EvaluationQueue) materializeAudioPath(ctx context.Context, storedPath string) (string, func(), error) {
	noop := func() {}
	trimmed := strings.TrimSpace(storedPath)
	if trimmed == "" {
		return "", noop, nil
	}
	if localizer, ok := q.blobStore.(blob.Localizer); ok {
		return localizer.MaterializeLocal(ctx, trimmed)
	}
	return trimmed, noop, nil
}

func NewEvaluationQueue(
	sessionRepo repository.TestSessionRepository,
	questionRepo repository.QuestionRepository,
	transcriber ai.Transcriber,
	provider ai.Provider,
) *EvaluationQueue {
	return &EvaluationQueue{
		sessionRepo:           sessionRepo,
		questionRepo:          questionRepo,
		evaluator:             NewEvaluator(),
		transcriber:           transcriber,
		provider:              provider,
		allowClientTranscript: os.Getenv("ALLOW_CLIENT_TRANSCRIPT") == "true",
		requireNeural:         os.Getenv("REQUIRE_NEURAL_EVALUATION") == "true",
	}
}

func evaluationWorkerCount() int {
	raw := strings.TrimSpace(os.Getenv("AI_EVAL_WORKERS"))
	if raw == "" {
		return 3
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	if n > 8 {
		return 8
	}
	return n
}

func (q *EvaluationQueue) Run(ctx context.Context) {
	workers := evaluationWorkerCount()
	var wg sync.WaitGroup

	// Start bounded worker goroutines polling ClaimEvaluationJob concurrently.
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			ticker := time.NewTicker(1 * time.Second)
			defer ticker.Stop()
			for {
				for {
					if ctx.Err() != nil {
						return
					}
					job, err := q.sessionRepo.ClaimEvaluationJob(ctx)
					if err != nil {
						break
					}
					q.processJob(ctx, job)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}(i)
	}

	// Coordinator maintains stale-job recovery and atomic queue metrics.
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-ticker.C:
			_, _ = q.sessionRepo.ReapStaleEvaluationJobs(ctx)
			q.refreshMetrics(ctx)
		}
	}
}

func (q *EvaluationQueue) refreshMetrics(ctx context.Context) {
	stats, err := q.sessionRepo.EvaluationQueueStats(ctx)
	if err != nil {
		return
	}
	evalQueued.Store(int64(stats.Queued))
	evalProcessing.Store(int64(stats.Processing))
	evalRetryable.Store(int64(stats.RetryableFailed))
	evalFailed.Store(int64(stats.PermanentlyFailed))
	evalOldestAgeSec.Store(stats.OldestProcessingAgeSec)
}

func (q *EvaluationQueue) loadQuestion(ctx context.Context, sessionID, questionID string) *models.Question {
	if assignment, err := q.sessionRepo.GetAssignedQuestion(ctx, sessionID, questionID); err == nil && assignment != nil {
		if snap := questionFromSnapshot(*assignment); snap != nil {
			return snap
		}
	}
	if live, err := q.questionRepo.GetByID(ctx, questionID); err == nil && live != nil {
		return live
	}
	return nil
}

func (q *EvaluationQueue) processJob(ctx context.Context, job *models.EvaluationJob) {
	evaluations, err := q.sessionRepo.GetSessionEvaluations(ctx, job.SessionID)
	if err != nil {
		q.fail(ctx, job, err)
		return
	}
	var evaluation *models.EvaluationResult
	for index := range evaluations {
		if evaluations[index].ID == job.EvaluationID {
			evaluation = &evaluations[index]
			break
		}
	}
	if evaluation == nil {
		q.fail(ctx, job, errors.New("evaluation not found"))
		return
	}

	if job.Mode == "writing" {
		q.processWritingJob(ctx, job, evaluation)
		return
	}

	evaluation.FeedbackStatus = "transcribing"
	_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)

	localAudioPath := ""
	cleanupAudio := func() {}
	if job.AudioPath != "" {
		var matErr error
		localAudioPath, cleanupAudio, matErr = q.materializeAudioPath(ctx, job.AudioPath)
		if matErr != nil {
			log.Printf("[EvaluationQueue] failed to materialize audio for job %s: %v", job.ID, matErr)
			evaluation.FeedbackStatus = "retryable_failed"
			evaluation.LastError = "audio file is temporarily unavailable"
			_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
			q.fail(ctx, job, matErr)
			return
		}
		defer cleanupAudio()
	}

	transcript := strings.TrimSpace(job.ClientTranscript)
	transcriptSource := "client"
	if q.transcriber != nil && localAudioPath != "" {
		serverTranscript, transcribeErr := q.transcriber.Transcribe(ctx, localAudioPath, job.AudioMIME)
		if transcribeErr != nil {
			if errors.Is(transcribeErr, ai.ErrEmptyTranscript) {
				questionType := "SPEAKING_SAMPLE"
				var keywords []string
				if question := q.loadQuestion(ctx, job.SessionID, job.QuestionID); question != nil {
					questionType = question.Type
					keywords = extractContextKeywords(question.ContentPayload)
				}
				result := q.evaluator.EvaluateSpeaking(job.SessionID, job.QuestionID, questionType, "", evaluation.SpeakingDuration, keywords)
				result.ID = evaluation.ID
				result.ResponseID = evaluation.ResponseID
				result.AudioURL = evaluation.AudioURL
				result.Status = "EMPTY"
				result.Score = 0
				result.CEFRLevel = "Pre-A1"
				result.Transcript = ""
				result.TranscriptSource = "server"
				result.Pronunciation = evaluation.Pronunciation
				result.Provider = "practice_feedback"
				result.EvaluatorVersion = "2026.1"
				result.FeedbackStatus = "completed"
				result.LastError = ""
				result.RetryCount = job.Attempts
				result.CreatedAt = evaluation.CreatedAt
				BuildSpeakingRubric(&result, "")
				if err := q.finalizeJobResult(ctx, job, &result, 0, false); err != nil {
					q.fail(ctx, job, err)
					return
				}
				return
			}
			log.Printf("[EvaluationQueue] transcription failed for job %s: %v", job.ID, transcribeErr)
			evaluation.FeedbackStatus = "retryable_failed"
			evaluation.LastError = "speech transcription temporarily unavailable"
			_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
			q.fail(ctx, job, transcribeErr)
			return
		}
		transcript = serverTranscript
		transcriptSource = "server"
	} else if !q.allowClientTranscript {
		evaluation.Status = "INSUFFICIENT"
		evaluation.Score = 0
		evaluation.Transcript = ""
		evaluation.TranscriptSource = "none"
		evaluation.FeedbackStatus = "unsupported"
		evaluation.LastError = "server-side transcription is not configured"
		evaluation.Provider = "practice_feedback"
		evaluation.EvaluatorVersion = "2026.1"
		_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
		_ = q.sessionRepo.CompleteEvaluationJob(ctx, job.ID)
		return
	}

	evaluation.FeedbackStatus = "evaluating"
	_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)

	questionType := "SPEAKING_SAMPLE"
	var keywords []string
	var promptText string
	if question := q.loadQuestion(ctx, job.SessionID, job.QuestionID); question != nil {
		questionType = question.Type
		keywords = extractContextKeywords(question.ContentPayload)
		promptText = questionPromptText(question.Type, question.ContentPayload, "")
	}

	effectiveDuration := evaluation.SpeakingDuration
	var speechMetrics *ai.SpeechMetrics
	if localAudioPath != "" {
		if metrics, metricsErr := ai.AnalyzeSpeech(ctx, localAudioPath, transcript); metricsErr == nil && metrics != nil {
			speechMetrics = metrics
			if metrics.DurationSec > 0 && metrics.DurationSec <= 3600 {
				effectiveDuration = metrics.DurationSec
			}
		} else if metricsErr != nil {
			log.Printf("[EvaluationQueue] speech metrics unavailable: %v", metricsErr)
		}
	}

	result := q.evaluator.EvaluateSpeaking(job.SessionID, job.QuestionID, questionType, transcript, effectiveDuration, keywords)
	result.ID = evaluation.ID
	result.ResponseID = evaluation.ResponseID
	result.AudioURL = evaluation.AudioURL
	result.Transcript = transcript
	result.TranscriptSource = transcriptSource
	// Client-measured clarity feedback is display-only and must survive the
	// transcription/evaluation cycle unchanged.
	result.Pronunciation = evaluation.Pronunciation
	result.Provider = "practice_feedback"
	result.EvaluatorVersion = "2026.1"
	result.FeedbackStatus = "completed"
	result.RetryCount = job.Attempts
	result.CreatedAt = evaluation.CreatedAt

	if speechMetrics != nil {
		result.SpeechRate = speechMetrics.SpeechRate
		result.PauseRatio = speechMetrics.PauseRatio
		result.PauseCount = speechMetrics.PauseCount
		result.FillerCount = speechMetrics.FillerCount
		result.PronunciationStability = speechMetrics.PronunciationStability
		result.Pauses = nil
		for _, pause := range speechMetrics.Pauses {
			result.Pauses = append(result.Pauses, models.SpeechPause{Start: pause.Start, End: pause.End})
		}
	}

	if result.Status != "EMPTY" {
		if evaluator, ok := q.provider.(ai.Evaluator); ok {
			neural, neuralErr := evaluator.Evaluate(ctx, ai.EnrichInput{
				QuestionType: questionType,
				Prompt:       promptText,
				Response:     transcript,
				Transcript:   transcript,
				RuleScore:    result.Score,
				RuleStatus:   result.Status,
				WordCount:    result.WordCount,
				DurationSec:  effectiveDuration,
			})
			switch {
			case neuralErr != nil && q.requireNeural:
				log.Printf("[EvaluationQueue] neural evaluation required but failed for job %s: %v", job.ID, neuralErr)
				evaluation.FeedbackStatus = "retryable_failed"
				evaluation.LastError = "automated evaluation temporarily unavailable"
				_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
				q.fail(ctx, job, neuralErr)
				return
			case neuralErr != nil:
				// A provider outage must not lose the learner's result: the
				// deterministic rubric is still a valid, explainable score.
				log.Printf("[EvaluationQueue] neural evaluation unavailable, keeping rubric result: %v", neuralErr)
				result.LastError = "automated feedback fallback used"
			default:
				log.Printf("[EvaluationQueue] %s rubric %.2f -> model %.2f (%s)", questionType, result.Score, neural.Score, neural.Model)
				result.Score = neural.Score
				result.CEFRLevel = neural.CEFR
				result.Feedback = neural.Feedback
				result.Provider = neural.Provider
				result.EvaluatorVersion = neural.Model
				result.EvidenceSpans = nil
				for _, span := range neural.Evidence {
					result.EvidenceSpans = append(result.EvidenceSpans, models.EvidenceSpan{
						Start: span.Start, End: span.End, Text: span.Text,
						Label: span.Label, Suggestion: span.Suggestion,
					})
				}
			}
		} else if q.requireNeural {
			evaluation.Status = "INSUFFICIENT"
			evaluation.Score = 0
			evaluation.FeedbackStatus = "unsupported"
			evaluation.LastError = "neural evaluator is required but not configured"
			_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
			_ = q.sessionRepo.CompleteEvaluationJob(ctx, job.ID)
			return
		}
	}

	BuildSpeakingRubric(&result, transcript)

	if err := q.finalizeJobResult(ctx, job, &result, result.Score, result.Score >= 0.6); err != nil {
		q.fail(ctx, job, err)
		return
	}
}

func (q *EvaluationQueue) processWritingJob(ctx context.Context, job *models.EvaluationJob, evaluation *models.EvaluationResult) {
	evaluation.FeedbackStatus = "evaluating"
	_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)

	questionType := "WRITING_SAMPLE"
	var prompt string
	var keywords []string
	if question := q.loadQuestion(ctx, job.SessionID, job.QuestionID); question != nil {
		questionType = question.Type
		prompt = questionPromptText(question.Type, question.ContentPayload, job.QuestionID)
		keywords = extractContextKeywords(question.ContentPayload)
	}
	responseText := strings.TrimSpace(job.ClientTranscript)

	// The rubric always produces a fallback result first; the model may improve
	// it, but its absence must not lose the submission.
	result := q.evaluator.EvaluateWriting(job.SessionID, job.QuestionID, questionType, responseText, keywords)
	result.ID = evaluation.ID
	result.ResponseID = evaluation.ResponseID
	result.Provider = "practice_feedback"
	result.EvaluatorVersion = "2026.1"
	result.FeedbackStatus = "completed"
	result.RetryCount = job.Attempts
	result.CreatedAt = evaluation.CreatedAt

	if result.Status != "EMPTY" {
		if evaluator, ok := q.provider.(ai.Evaluator); ok {
			neural, err := evaluator.Evaluate(ctx, ai.EnrichInput{
				QuestionType: questionType,
				Prompt:       prompt,
				Response:     responseText,
				RuleScore:    result.Score,
				RuleStatus:   result.Status,
				WordCount:    result.WordCount,
			})
			switch {
			case err != nil && q.requireNeural:
				log.Printf("[EvaluationQueue] writing neural evaluation required but failed for job %s: %v", job.ID, err)
				evaluation.FeedbackStatus = "retryable_failed"
				evaluation.LastError = "automated evaluation temporarily unavailable"
				_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
				q.fail(ctx, job, err)
				return
			case err != nil:
				log.Printf("[EvaluationQueue] neural evaluation unavailable, keeping rubric result: %v", err)
				result.LastError = "automated feedback fallback used"
			default:
				log.Printf("[EvaluationQueue] %s rubric %.2f -> model %.2f (%s)", questionType, result.Score, neural.Score, neural.Model)
				result.Score = neural.Score
				result.CEFRLevel = neural.CEFR
				result.Feedback = neural.Feedback
				result.Provider = neural.Provider
				result.EvaluatorVersion = neural.Model
				result.EvidenceSpans = nil
				for _, span := range neural.Evidence {
					result.EvidenceSpans = append(result.EvidenceSpans, models.EvidenceSpan{
						Start: span.Start, End: span.End, Text: span.Text,
						Label: span.Label, Suggestion: span.Suggestion,
					})
				}
			}
		} else if q.requireNeural {
			evaluation.Status = "INSUFFICIENT"
			evaluation.Score = 0
			evaluation.FeedbackStatus = "unsupported"
			evaluation.LastError = "neural evaluator is required but not configured"
			_ = q.sessionRepo.UpdateEvaluation(ctx, evaluation)
			_ = q.sessionRepo.CompleteEvaluationJob(ctx, job.ID)
			return
		}
	}

	if err := q.finalizeJobResult(ctx, job, &result, result.Score, result.Score >= 0.6); err != nil {
		q.fail(ctx, job, err)
		return
	}
}

func (q *EvaluationQueue) finalizeJobResult(ctx context.Context, job *models.EvaluationJob, result *models.EvaluationResult, score float64, isCorrect bool) error {
	return q.sessionRepo.WithTx(ctx, func(ctx context.Context) error {
		if err := q.sessionRepo.UpdateEvaluation(ctx, result); err != nil {
			return err
		}
		if err := q.sessionRepo.UpdateResponseScore(ctx, job.SessionID, job.QuestionID, score, isCorrect); err != nil {
			return err
		}
		return q.sessionRepo.CompleteEvaluationJob(ctx, job.ID)
	})
}

func (q *EvaluationQueue) fail(ctx context.Context, job *models.EvaluationJob, err error) {
	persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// If the worker context was cancelled during graceful shutdown, release the
	// job back to the queue quickly instead of burning it to permanently_failed.
	if ctx.Err() != nil {
		log.Printf("[EvaluationQueue] job %s interrupted by shutdown, requeuing: %v", job.ID, err)
		_ = q.sessionRepo.FailEvaluationJob(persistCtx, job.ID, time.Now().UTC().Add(5*time.Second), "interrupted by server restart")
		return
	}

	backoff := time.Duration(job.Attempts*job.Attempts) * 10 * time.Second
	if backoff > 5*time.Minute {
		backoff = 5 * time.Minute
	}
	log.Printf("[EvaluationQueue] job %s failed: %v", job.ID, err)
	_ = q.sessionRepo.FailEvaluationJob(persistCtx, job.ID, time.Now().UTC().Add(backoff), err.Error())
	if job.Attempts >= job.MaxAttempts && job.EvaluationID != "" {
		if evaluations, listErr := q.sessionRepo.GetSessionEvaluations(persistCtx, job.SessionID); listErr == nil {
			for _, evaluation := range evaluations {
				if evaluation.ID == job.EvaluationID {
					evaluation.Status = "FAILED"
					evaluation.FeedbackStatus = "permanently_failed"
					evaluation.LastError = "automated evaluation failed after retries"
					_ = q.sessionRepo.UpdateEvaluation(persistCtx, &evaluation)
					break
				}
			}
		}
	}
}

func (q *EvaluationQueue) EnqueueAudioEvaluation(
	ctx context.Context,
	sessionID, questionID, evaluationID, audioPath, audioMIME, clientTranscript string,
) error {
	now := time.Now().UTC()
	return q.sessionRepo.CreateEvaluationJob(ctx, &models.EvaluationJob{
		ID:               uuid.New().String(),
		SessionID:        sessionID,
		QuestionID:       questionID,
		EvaluationID:     evaluationID,
		AudioPath:        audioPath,
		AudioMIME:        audioMIME,
		ClientTranscript: clientTranscript,
		Mode:             "speaking",
		Status:           "queued",
		Attempts:         0,
		MaxAttempts:      3,
		NextAttemptAt:    now,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
}

func (q *EvaluationQueue) PendingForSession(ctx context.Context, sessionID string) (int, error) {
	return q.sessionRepo.CountPendingEvaluationJobs(ctx, sessionID)
}

func (q *EvaluationQueue) EnqueueWritingEvaluation(
	ctx context.Context,
	sessionID, questionID, evaluationID, text string,
) error {
	now := time.Now().UTC()
	return q.sessionRepo.CreateEvaluationJob(ctx, &models.EvaluationJob{
		ID:               uuid.New().String(),
		SessionID:        sessionID,
		QuestionID:       questionID,
		EvaluationID:     evaluationID,
		ClientTranscript: text,
		Mode:             "writing",
		Status:           "queued",
		Attempts:         0,
		MaxAttempts:      3,
		NextAttemptAt:    now,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
}
