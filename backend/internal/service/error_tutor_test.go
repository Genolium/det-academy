package service

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"errors"
	"testing"
)

type mockTutorAIClient struct {
	response string
	err      error
}

func (m mockTutorAIClient) CompleteJSON(_ context.Context, _, _, _ string, _ float64) (string, error) {
	return m.response, m.err
}

func TestGenerateErrorTutorDeterministicAndAntiHallucination(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	userID := "tutor-user-1"

	svc := NewStudyService(store, nil, nil)
	_, err := svc.SaveError(ctx, userID, models.SaveErrorRequest{
		QuestionType:  "C_TEST",
		Skill:         "reading",
		Prompt:        "Complete the paragraph about scientific research methods.",
		UserAnswer:    "resear",
		CorrectAnswer: "research",
	})
	if err != nil {
		t.Fatalf("seed error failed: %v", err)
	}

	// 1. Without AI provider -> deterministic grounded RAG fallback
	respFallback, err := svc.GenerateErrorTutor(ctx, userID, models.ErrorTutorRequest{})
	if err != nil {
		t.Fatalf("deterministic fallback failed: %v", err)
	}
	if respFallback.Mode != "deterministic_rag_fallback" {
		t.Fatalf("expected deterministic_rag_fallback, got %q", respFallback.Mode)
	}
	if len(respFallback.Citations) == 0 || respFallback.Citations[0].ChunkID != "DET-RUB-01" {
		t.Fatalf("expected DET-RUB-01 top citation for C_TEST, got %#v", respFallback.Citations)
	}
	if respFallback.GroundingConfidence < 0.85 {
		t.Fatalf("expected high grounding confidence, got %v", respFallback.GroundingConfidence)
	}

	// 2. LLM cites one real chunk + one fabricated hallucinated chunk -> fabricated ID must be stripped!
	svc.SetAIProvider(mockTutorAIClient{
		response: `{
			"diagnosis": "Основные ошибки связаны с восстановлением суффиксов в C-Test [DET-RUB-01].",
			"drillPlan": [
				{"step": 1, "skill": "reading", "title": "Морфология", "action": "Повторите 10 карточек C-Test"}
			],
			"citedIds": ["DET-RUB-01", "DET-FAKE-999"]
		}`,
	})
	respLLM, err := svc.GenerateErrorTutor(ctx, userID, models.ErrorTutorRequest{})
	if err != nil {
		t.Fatalf("grounded llm tutor failed: %v", err)
	}
	if respLLM.Mode != "llm_grounded" {
		t.Fatalf("expected llm_grounded, got %q", respLLM.Mode)
	}
	if len(respLLM.Citations) != 1 || respLLM.Citations[0].ChunkID != "DET-RUB-01" {
		t.Fatalf("hallucinated citation was not filtered out: %#v", respLLM.Citations)
	}
	if respLLM.GroundingConfidence >= 0.90 {
		t.Fatalf("expected confidence penalty when hallucinated citation was stripped, got %v", respLLM.GroundingConfidence)
	}

	// 3. LLM error -> seamless fallback with zero 500 failure
	svc.SetAIProvider(mockTutorAIClient{err: errors.New("upstream timeout")})
	respErrFB, err := svc.GenerateErrorTutor(ctx, userID, models.ErrorTutorRequest{})
	if err != nil || respErrFB.Mode != "deterministic_rag_fallback" {
		t.Fatalf("expected graceful fallback on LLM error, got err=%v mode=%v", err, respErrFB)
	}
}
