package service

import (
	"det-academy-backend/internal/models"
	"math"
	mathRand "math/rand"
	"testing"
)

func TestFisherInformationPeaksAtItemDifficulty(t *testing.T) {
	b := 0.5
	a := 1.4
	atDifficulty := FisherInformation2PL(b, b, a)
	farAway := FisherInformation2PL(b+2.0, b, a)
	if atDifficulty <= farAway {
		t.Fatalf("expected Fisher info at theta=b (%v) > far away (%v)", atDifficulty, farAway)
	}
	higherA := FisherInformation2PL(b, b, 2.0)
	if higherA <= atDifficulty {
		t.Fatalf("expected higher discrimination a=2.0 info (%v) > a=1.4 (%v)", higherA, atDifficulty)
	}
}

func TestEstimateThetaEAPMonotonicityAndSE(t *testing.T) {
	itemsEasyRight := []IRTResponsePoint{
		{DifficultyB: -0.6, DiscriminationA: 1.2, ScoreRatio: 1.0},
		{DifficultyB: 0.0, DiscriminationA: 1.2, ScoreRatio: 1.0},
		{DifficultyB: 0.5, DiscriminationA: 1.2, ScoreRatio: 1.0},
		{DifficultyB: 1.0, DiscriminationA: 1.2, ScoreRatio: 1.0},
	}
	thetaHigh, se4 := EstimateThetaEAP(0.0, 1.5, itemsEasyRight)
	if thetaHigh <= 0.8 {
		t.Fatalf("expected positive theta for all-correct medium/hard items, got %v", thetaHigh)
	}
	if se4 >= 1.5 {
		t.Fatalf("expected posterior SE (%v) < prior SD (1.5)", se4)
	}

	moreItems := append(append([]IRTResponsePoint{}, itemsEasyRight...), itemsEasyRight...)
	_, se8 := EstimateThetaEAP(0.0, 1.5, moreItems)
	if se8 >= se4 {
		t.Fatalf("expected SE to decrease as items double: se4=%v, se8=%v", se4, se8)
	}

	itemsWrong := []IRTResponsePoint{
		{DifficultyB: -0.6, DiscriminationA: 1.2, ScoreRatio: 0.0},
		{DifficultyB: -1.0, DiscriminationA: 1.2, ScoreRatio: 0.0},
		{DifficultyB: -1.5, DiscriminationA: 1.2, ScoreRatio: 0.0},
	}
	thetaLow, _ := EstimateThetaEAP(0.0, 1.5, itemsWrong)
	if thetaLow >= -0.8 {
		t.Fatalf("expected negative theta for missed easy items, got %v", thetaLow)
	}
}

func TestSelectMaxInformationQuestionsPrioritizesMatchedItems(t *testing.T) {
	bMatched := 0.5
	bFar := -2.5
	candidates := make([]models.Question, 0, 12)
	for i := 0; i < 6; i++ {
		bm := bMatched
		candidates = append(candidates, models.Question{
			ID:             "match-" + string(rune('a'+i)),
			Type:           "READ_SELECT",
			DifficultyBand: "B2",
			IrtB:           &bm,
		})
	}
	for i := 0; i < 6; i++ {
		bf := bFar
		candidates = append(candidates, models.Question{
			ID:             "far-" + string(rune('a'+i)),
			Type:           "READ_SELECT",
			DifficultyBand: "A2",
			IrtB:           &bf,
		})
	}

	rng := mathRand.New(mathRand.NewSource(42))
	selected := SelectMaxInformationQuestions(0.5, candidates, 3, rng)
	if len(selected) != 3 {
		t.Fatalf("expected 3 selected questions, got %d", len(selected))
	}
	for _, q := range selected {
		if q.IrtB == nil || math.Abs(*q.IrtB-bMatched) > 0.01 {
			t.Fatalf("expected matched-difficulty item selected via MFI, got id=%s b=%v", q.ID, q.IrtB)
		}
	}
}
