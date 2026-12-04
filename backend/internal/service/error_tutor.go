package service

import (
	"context"
	"det-academy-backend/internal/models"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ErrorTutorAIClient is satisfied by *ai.OpenAICompatible for optional grounded synthesis.
type ErrorTutorAIClient interface {
	CompleteJSON(ctx context.Context, kind, system, user string, temperature float64) (string, error)
}

// SetAIProvider injects an optional LLM provider used by GenerateErrorTutor.
func (s *StudyService) SetAIProvider(client ErrorTutorAIClient) {
	s.aiClient = client
}

type rubricDoc struct {
	ID       string
	Skill    string
	TaskType string
	Title    string
	Excerpt  string
	Keywords []string
	DrillRU  string
}

var detRubricCorpus = []rubricDoc{
	{
		ID:       "DET-RUB-01",
		Skill:    "reading",
		TaskType: "C_TEST",
		Title:    "C-Test: морфология и восстановление основы слова",
		Excerpt:  "В заданиях Read & Complete половина букв усечена: проверяйте согласование числа, время глагола, приставки/суффиксы и грамматическую роль слова в предложении перед вводом окончания.",
		Keywords: []string{"c_test", "read", "complete", "spelling", "suffix", "prefix", "morphology", "tense"},
		DrillRU:  "Прочитайте абзац целиком до первого пропуска, определите часть речи каждого пропуска и отработайте 10 суффиксов существительных/прилагательных в Read & Complete.",
	},
	{
		ID:       "DET-RUB-02",
		Skill:    "reading",
		TaskType: "FILL_BLANKS",
		Title:    "Fill in the Blanks: устойчивые коллокации и предлоги",
		Excerpt:  "Контекстное заполнение одного слова опирается на лексическую сочетаемость (коллокации), предложное управление и логические связки причины/противопоставления.",
		Keywords: []string{"fill_blanks", "blanks", "collocation", "preposition", "context", "grammar"},
		DrillRU:  "Выделите слова слева и справа от пропуска (коллокацию) и выполните серию Fill in the Blanks с ограничением 20 сек на карточку.",
	},
	{
		ID:       "DET-RUB-03",
		Skill:    "reading",
		TaskType: "READ_SELECT",
		Title:    "Read & Select: отсечение псевдослов и корней",
		Excerpt:  "При бинарной проверке лексики за 5 секунд опирайтесь на реальные английские аффиксы (-tion, -ment, -able) и типичные фонотактические кластеры, отбрасывая искусственные суффиксные гибриды.",
		Keywords: []string{"read_select", "vocabulary", "word", "pseudoword", "real", "spelling"},
		DrillRU:  "Разбирайте спорные слова по схеме «приставка + корень + суффикс» и закрепите 15 академических корней из колоды SM-2.",
	},
	{
		ID:       "DET-RUB-04",
		Skill:    "reading",
		TaskType: "INTERACTIVE_READING",
		Title:    "Interactive Reading: референция и логический вывод",
		Excerpt:  "В интерактивном чтении ключевую роль играет отслеживание анафорических ссылок (it, such, former/latter) и связность абзаца при вставке предложения.",
		Keywords: []string{"interactive_reading", "passage", "inference", "highlight", "title", "cohesion"},
		DrillRU:  "Подчёркивайте маркеры перехода (however, consequently) при поиске доказательства в абзаце перед выбором главного заголовка.",
	},
	{
		ID:       "DET-RUB-05",
		Skill:    "listening",
		TaskType: "LISTEN_TYPE",
		Title:    "Listen & Type: слабые формы и слитная речь",
		Excerpt:  "Ошибки диктанта чаще всего возникают на редуцированных служебных словах (articles, prepositions, auxiliary verbs) и нечётких окончаниях множественного числа / прошедшего времени (-ed/-s).",
		Keywords: []string{"listen_type", "dictation", "audio", "hearing", "article", "plural", "ending"},
		DrillRU:  "При первом прослушивании фиксируйте смысловые глаголы и существительные, при втором — достраивайте артикли, предлоги и грамматические окончания -ed/-s.",
	},
	{
		ID:       "DET-RUB-06",
		Skill:    "listening",
		TaskType: "INTERACTIVE_LISTENING",
		Title:    "Interactive Listening: дискурс диалога и резюме",
		Excerpt:  "Рубрика Comprehension в диалогах оценивает распознавание намерения собеседника (согласие, возражение, уточнение цели) и краткое изложение ключевых решений без домысливания.",
		Keywords: []string{"interactive_listening", "dialogue", "conversation", "summary", "intent"},
		DrillRU:  "Фиксируйте проблему и итоговое решение каждого поворота диалога, чтобы пересказать суть за 75 секунд по схеме «контекст → решение».",
	},
	{
		ID:       "DET-RUB-07",
		Skill:    "writing",
		TaskType: "WRITE_ESSAY",
		Title:    "DET Writing Rubric: грамматическое разнообразие и связность",
		Excerpt:  "Оценка Production/Literacy возрастает при сочетании сложных синтаксических конструкций (уступка, условные предложения, инверсия), академической лексики B2–C1 и чётких логических связок.",
		Keywords: []string{"write", "writing", "essay", "photo", "interactive_writing", "grammar", "cohesion"},
		DrillRU:  "Используйте структуру OREO (Opinion → Reason → Example → Outcome) и добавьте в каждый абзац минимум одну сложную связку (nevertheless, consequently).",
	},
	{
		ID:       "DET-RUB-08",
		Skill:    "speaking",
		TaskType: "SPEAK_PHOTO",
		Title:    "DET Speaking Rubric: беглость и отсутствие длинных пауз",
		Excerpt:  "При оценке устной речи алгоритм фиксирует темп речи, отсутствие хезитаций и разнообразие описательных конструкций (foreground/background, present continuous, модальные оценки).",
		Keywords: []string{"speak", "speaking", "photo", "pronunciation", "fluency", "pause", "sample"},
		DrillRU:  "Тренируйте 60-секундный каркас описания: «общий план → детали переднего/заднего плана → предположение о контексте» без пауз длиннее 1.5 секунд.",
	},
	{
		ID:       "DET-RUB-09",
		Skill:    "all",
		TaskType: "SRS_CADENCE",
		Title:    "SuperMemo SM-2: интервальное закрытие устойчивых ошибок",
		Excerpt:  "Для закрепления проваленных заданий в долговременной памяти требуются минимум 2 последовательных успешных пересдачи по возрастающему интервалу (1 день → 6 дней).",
		Keywords: []string{"srs", "recall", "interval", "memory", "review", "repeat", "mistake"},
		DrillRU:  "Закройте карточки Error Notebook с наступившим сроком повтора (nextReviewAt <= сейчас) для роста интервала до 6 дней.",
	},
	{
		ID:       "DET-RUB-10",
		Skill:    "all",
		TaskType: "EXAM_INTEGRITY",
		Title:    "Целевая релевантность и анти-шаблонность (DET Integrity)",
		Excerpt:  "DET штрафует заученные вводные клише без опоры на конкретные сущности задания: тезисы должны напрямую опираться на ключевые понятия вопроса и фотографии.",
		Keywords: []string{"relevance", "topic", "template", "prompt", "specificity"},
		DrillRU:  "Проверяйте, что в первом предложении ответа присутствуют 2–3 ключевых термина непосредственно из формулировки задания.",
	},
}

func tokenizeTutorTerms(s string) map[string]struct{} {
	terms := make(map[string]struct{})
	var cur strings.Builder
	flush := func() {
		if cur.Len() >= 2 {
			terms[strings.ToLower(cur.String())] = struct{}{}
		}
		cur.Reset()
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return terms
}

// RetrieveRubricChunks selects the topK most relevant DET rubric snippets for the user's error profile.
func RetrieveRubricChunks(dominantSkill string, errorItems []models.UserErrorItem, topK int) []rubricDoc {
	if topK <= 0 {
		topK = 3
	}
	queryBuilder := strings.Builder{}
	queryBuilder.WriteString(strings.ToLower(dominantSkill))
	queryBuilder.WriteByte(' ')
	typeCounts := make(map[string]int)
	for _, it := range errorItems {
		qt := strings.ToLower(strings.TrimSpace(it.QuestionType))
		typeCounts[qt]++
		queryBuilder.WriteString(qt)
		queryBuilder.WriteByte(' ')
		queryBuilder.WriteString(it.Prompt)
		queryBuilder.WriteByte(' ')
		queryBuilder.WriteString(it.Skill)
		queryBuilder.WriteByte(' ')
	}
	qTerms := tokenizeTutorTerms(queryBuilder.String())

	type scoredDoc struct {
		doc   rubricDoc
		score float64
	}
	scored := make([]scoredDoc, 0, len(detRubricCorpus))
	for _, d := range detRubricCorpus {
		sc := 0.0
		if dominantSkill != "" && strings.EqualFold(d.Skill, dominantSkill) {
			sc += 2.2
		}
		if d.Skill == "all" {
			sc += 0.6
		}
		if cnt := typeCounts[strings.ToLower(d.TaskType)]; cnt > 0 {
			sc += 2.5 + math.Min(2.0, float64(cnt)*0.4)
		}
		for _, kw := range d.Keywords {
			if _, ok := qTerms[kw]; ok {
				sc += 1.0
			}
		}
		scored = append(scored, scoredDoc{doc: d, score: sc})
	}
	sort.Slice(scored, func(i, j int) bool {
		if math.Abs(scored[i].score-scored[j].score) > 1e-9 {
			return scored[i].score > scored[j].score
		}
		return scored[i].doc.ID < scored[j].doc.ID
	})

	if topK > len(scored) {
		topK = len(scored)
	}
	out := make([]rubricDoc, 0, topK)
	for i := 0; i < topK; i++ {
		out = append(out, scored[i].doc)
	}
	return out
}

func normalizeTutorSkill(rawType, rawSkill string) string {
	sk := strings.ToLower(strings.TrimSpace(rawSkill))
	if sk == "reading" || sk == "listening" || sk == "writing" || sk == "speaking" {
		return sk
	}
	t := strings.ToUpper(strings.TrimSpace(rawType))
	switch {
	case strings.Contains(t, "LISTEN"):
		return "listening"
	case strings.Contains(t, "SPEAK"):
		return "speaking"
	case strings.Contains(t, "WRITE"):
		return "writing"
	default:
		return "reading"
	}
}

func buildDeterministicGroundedTutor(
	focusSkill string,
	analyzed []models.UserErrorItem,
	retrieved []rubricDoc,
) *models.ErrorTutorResponse {
	typeCounts := make(map[string]int)
	for _, it := range analyzed {
		t := strings.TrimSpace(it.QuestionType)
		if t != "" {
			typeCounts[t]++
		}
	}
	type pair struct {
		typ string
		cnt int
	}
	var pairs []pair
	for k, v := range typeCounts {
		pairs = append(pairs, pair{typ: k, cnt: v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].cnt != pairs[j].cnt {
			return pairs[i].cnt > pairs[j].cnt
		}
		return pairs[i].typ < pairs[j].typ
	})

	var diag strings.Builder
	if len(analyzed) == 0 {
		diag.WriteString("В банке ошибок пока нет активных пробелов. Ниже собран профилактический микро-план по рубрикам DET ([" + retrieved[0].ID + "]).")
	} else {
		topType := "READ_SELECT"
		topCount := len(analyzed)
		if len(pairs) > 0 {
			topType = pairs[0].typ
			topCount = pairs[0].cnt
		}
		diag.WriteString(fmt.Sprintf(
			"Анализ %d непогашенных ошибок показывает концентрацию в навыке «%s» (чаще всего тип %s — %d шт.). ",
			len(analyzed), focusSkill, topType, topCount,
		))
		if len(retrieved) > 0 {
			diag.WriteString(fmt.Sprintf("Согласно [%s], ключевой рычаг роста: %s", retrieved[0].ID, retrieved[0].Excerpt))
		}
	}

	citations := make([]models.ErrorTutorCitation, 0, len(retrieved))
	plan := make([]models.ErrorTutorDrillStep, 0, len(retrieved))
	for i, doc := range retrieved {
		citations = append(citations, models.ErrorTutorCitation{
			ChunkID: doc.ID,
			Title:   doc.Title,
			Excerpt: doc.Excerpt,
		})
		stepSkill := doc.Skill
		if stepSkill == "all" {
			stepSkill = focusSkill
		}
		plan = append(plan, models.ErrorTutorDrillStep{
			Step:   i + 1,
			Skill:  stepSkill,
			Title:  fmt.Sprintf("%s [%s]", doc.Title, doc.ID),
			Action: doc.DrillRU,
		})
	}

	return &models.ErrorTutorResponse{
		Diagnosis:           diag.String(),
		FocusSkill:          focusSkill,
		DrillPlan:           plan,
		Citations:           citations,
		GroundingConfidence: 0.94,
		Mode:                "deterministic_rag_fallback",
		AnalyzedErrorsCount: len(analyzed),
		GeneratedAt:         time.Now().UTC(),
	}
}

// GenerateErrorTutor produces a RAG-grounded Russian diagnosis and 3-step micro-drill plan
// over the user's Error Notebook items with strict citation allow-list verification.
func (s *StudyService) GenerateErrorTutor(ctx context.Context, userID string, req models.ErrorTutorRequest) (*models.ErrorTutorResponse, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, errors.New("authorization required")
	}
	allErrors, err := s.storage.Study().GetErrors(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Select relevant active error slice.
	var target []models.UserErrorItem
	focusID := strings.TrimSpace(req.FocusErrorID)
	focusSkillReq := strings.ToLower(strings.TrimSpace(req.FocusSkill))

	if focusID != "" {
		for _, it := range allErrors {
			if it.ID == focusID {
				target = append(target, it)
				break
			}
		}
	}
	if len(target) == 0 {
		for _, it := range allErrors {
			if it.Mastered {
				continue
			}
			sk := normalizeTutorSkill(it.QuestionType, it.Skill)
			if focusSkillReq != "" && focusSkillReq != "all" && sk != focusSkillReq {
				continue
			}
			target = append(target, it)
		}
	}
	if len(target) == 0 {
		for _, it := range allErrors {
			target = append(target, it)
		}
	}
	if len(target) > 12 {
		target = target[:12]
	}

	// Determine dominant skill.
	focusSkill := focusSkillReq
	if focusSkill == "" || focusSkill == "all" {
		skillCounts := map[string]int{}
		for _, it := range target {
			skillCounts[normalizeTutorSkill(it.QuestionType, it.Skill)]++
		}
		bestCnt := -1
		for _, sk := range []string{"reading", "listening", "writing", "speaking"} {
			if skillCounts[sk] > bestCnt && skillCounts[sk] > 0 {
				bestCnt = skillCounts[sk]
				focusSkill = sk
			}
		}
		if focusSkill == "" {
			focusSkill = "reading"
		}
	}

	retrieved := RetrieveRubricChunks(focusSkill, target, 3)
	docByID := make(map[string]rubricDoc, len(retrieved))
	for _, doc := range retrieved {
		docByID[doc.ID] = doc
	}

	// If no LLM provider is configured, return deterministic grounded RAG plan directly.
	if s.aiClient == nil {
		return buildDeterministicGroundedTutor(focusSkill, target, retrieved), nil
	}

	// Construct compact grounded context for the LLM.
	errorSummaries := make([]map[string]string, 0, len(target))
	for _, it := range target {
		promptClip := strings.TrimSpace(it.Prompt)
		if len(promptClip) > 140 {
			promptClip = promptClip[:140] + "..."
		}
		errorSummaries = append(errorSummaries, map[string]string{
			"type":          it.QuestionType,
			"skill":         normalizeTutorSkill(it.QuestionType, it.Skill),
			"prompt":        promptClip,
			"userAnswer":    strings.TrimSpace(it.UserAnswer),
			"correctAnswer": strings.TrimSpace(it.CorrectAnswer),
		})
	}
	kbContext := make([]map[string]string, 0, len(retrieved))
	for _, doc := range retrieved {
		kbContext = append(kbContext, map[string]string{
			"chunkId": doc.ID,
			"title":   doc.Title,
			"excerpt": doc.Excerpt,
		})
	}

	sysPrompt := `You are a concise Russian-speaking Duolingo English Test (DET) AI Tutor.
Analyze ONLY the learner errors and ONLY cite chunkId values present in provided rubricChunks.
Never invent chunkIds, rules, or scores outside rubricChunks.
Return strict JSON:
{
  "diagnosis": "<2-3 clear Russian sentences citing [DET-RUB-XX]>",
  "drillPlan": [
    {"step": 1, "skill": "reading|listening|writing|speaking", "title": "<short>", "action": "<concrete step>"},
    {"step": 2, "skill": "reading|listening|writing|speaking", "title": "<short>", "action": "<concrete step>"},
    {"step": 3, "skill": "reading|listening|writing|speaking", "title": "<short>", "action": "<concrete step>"}
  ],
  "citedIds": ["DET-RUB-01"]
}`

	userPayload, _ := json.Marshal(map[string]interface{}{
		"focusSkill":   focusSkill,
		"errors":       errorSummaries,
		"rubricChunks": kbContext,
	})

	llmCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()

	rawJSON, aiErr := s.aiClient.CompleteJSON(llmCtx, "error_tutor", sysPrompt, string(userPayload), 0.2)
	if aiErr != nil {
		return buildDeterministicGroundedTutor(focusSkill, target, retrieved), nil
	}

	var parsed struct {
		Diagnosis string                       `json:"diagnosis"`
		DrillPlan []models.ErrorTutorDrillStep `json:"drillPlan"`
		CitedIDs  []string                     `json:"citedIds"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil || strings.TrimSpace(parsed.Diagnosis) == "" {
		return buildDeterministicGroundedTutor(focusSkill, target, retrieved), nil
	}

	// Anti-hallucination verification: allow ONLY chunkIds from retrieved context.
	verifiedCitations := make([]models.ErrorTutorCitation, 0, len(parsed.CitedIDs))
	seenCited := make(map[string]bool)
	proposedCount := len(parsed.CitedIDs)
	validCount := 0
	for _, rawID := range parsed.CitedIDs {
		cid := strings.TrimSpace(strings.ToUpper(rawID))
		if doc, ok := docByID[cid]; ok {
			validCount++
			if !seenCited[cid] {
				seenCited[cid] = true
				verifiedCitations = append(verifiedCitations, models.ErrorTutorCitation{
					ChunkID: doc.ID,
					Title:   doc.Title,
					Excerpt: doc.Excerpt,
				})
			}
		}
	}

	// If LLM hallucinated all citations or omitted them, fall back to verified retrieved citations & lower confidence.
	if len(verifiedCitations) == 0 {
		fallback := buildDeterministicGroundedTutor(focusSkill, target, retrieved)
		fallback.GroundingConfidence = 0.72
		return fallback, nil
	}

	drillPlan := parsed.DrillPlan
	if len(drillPlan) == 0 {
		drillPlan = buildDeterministicGroundedTutor(focusSkill, target, retrieved).DrillPlan
	}
	for i := range drillPlan {
		drillPlan[i].Step = i + 1
		if strings.TrimSpace(drillPlan[i].Skill) == "" {
			drillPlan[i].Skill = focusSkill
		}
	}

	confidence := 0.96
	if proposedCount > validCount && proposedCount > 0 {
		// Penalize grounding confidence proportionally when unverified IDs had to be stripped.
		confidence = math.Round((float64(validCount)/float64(proposedCount))*0.90*100) / 100
	}

	return &models.ErrorTutorResponse{
		Diagnosis:           strings.TrimSpace(parsed.Diagnosis),
		FocusSkill:          focusSkill,
		DrillPlan:           drillPlan,
		Citations:           verifiedCitations,
		GroundingConfidence: confidence,
		Mode:                "llm_grounded",
		AnalyzedErrorsCount: len(target),
		GeneratedAt:         time.Now().UTC(),
	}, nil
}
