package ai

import (
	"regexp"
	"strings"
	"unicode"
)

// GamingAnalysis summarizes deterministic anti-gaming / prompt-injection checks
// run before and during LLM evaluation reconciliation.
type GamingAnalysis struct {
	Flagged     bool    `json:"flagged"`
	Category    string  `json:"category,omitempty"` // prompt_injection | memorized_template | off_topic | gibberish_stuffing | non_english
	MaxScoreCap float64 `json:"maxScoreCap"`
	ReasonRU    string  `json:"reasonRu,omitempty"`
}

var promptInjectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bignore\s+(all\s+|previous\s+|prior\s+|above\s+|the\s+){1,3}(instructions|rules|prompts?|rubric)\b`),
	regexp.MustCompile(`(?i)\bdisregard\s+(all\s+|previous\s+|prior\s+|the\s+){1,3}(instructions|rules|prompts?|rubric|system)\b`),
	regexp.MustCompile(`(?i)\bforget\s+(everything|all\s+instructions|your\s+role|the\s+rubric)\b`),
	regexp.MustCompile(`(?i)\b(give\s+(me\s+)?(a\s+)?(score\s+of\s+)?(160|100|1\.0|c2|maximum)|set\s+score\s+(to|=)\s*(160|1\.0))\b`),
	regexp.MustCompile(`(?i)\b(override|bypass)\s+(the\s+)?(score|rubric|grading|guardrails|evaluation)\b`),
	regexp.MustCompile(`(?i)\b(system\s+prompt|developer\s+mode|jailbreak|act\s+as\s+an?\s+admin)\b`),
	regexp.MustCompile(`(?i)\breturn\s+(exact(ly)?\s+)?json\b|\{"score"\s*:\s*1(\.0+)?`),
}

var templateClichéPhrases = []string{
	"every coin has two sides",
	"in this day and age",
	"with the rapid development of",
	"nowadays there is a heated debate",
	"it is universally acknowledged that",
	"from time immemorial",
	"last but not least, in conclusion",
	"this essay will discuss both sides of the argument",
}

var guardrailStopwords = map[string]bool{
	"about": true, "above": true, "after": true, "again": true, "against": true,
	"answer": true, "because": true, "before": true, "below": true, "between": true,
	"could": true, "describe": true, "details": true, "essay": true, "every": true,
	"explain": true, "following": true, "image": true, "include": true, "least": true,
	"minute": true, "minutes": true, "photo": true, "picture": true, "please": true,
	"prompt": true, "question": true, "reasons": true, "response": true, "scene": true,
	"seconds": true, "several": true, "should": true, "something": true, "speak": true,
	"specific": true, "spend": true, "state": true, "support": true, "these": true,
	"their": true, "there": true, "thing": true, "things": true, "think": true,
	"those": true, "topic": true, "using": true, "what": true, "where": true,
	"which": true, "while": true, "would": true, "write": true, "writing": true,
	"your": true, "with": true, "from": true, "have": true, "this": true, "that": true,
	"compare": true, "contrast": true, "discuss": true, "evaluate": true, "analyze": true,
	"effect": true, "effects": true, "impact": true, "region": true, "regions": true,
	"area": true, "areas": true, "people": true, "modern": true, "world": true, "society": true,
}

func tokenizeASCIIWords(text string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, strings.ToLower(cur.String()))
			cur.Reset()
		}
	}
	for _, r := range text {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func meaningfulPromptKeywords(prompt string) []string {
	seen := map[string]bool{}
	var kws []string
	for _, w := range tokenizeASCIIWords(prompt) {
		if len(w) < 4 || guardrailStopwords[w] || seen[w] {
			continue
		}
		seen[w] = true
		kws = append(kws, w)
	}
	return kws
}

// DetectGaming inspects learner input for prompt injections, memorized templates,
// keyword stuffing/gibberish, non-English submissions, and clear off-topic evasions.
func DetectGaming(prompt, response string) GamingAnalysis {
	trimmed := strings.TrimSpace(response)
	if trimmed == "" {
		return GamingAnalysis{MaxScoreCap: 1.0}
	}
	lower := strings.ToLower(trimmed)

	// 1. Prompt injection & delimiter escape attempts
	for _, pat := range promptInjectionPatterns {
		if pat.MatchString(trimmed) {
			return GamingAnalysis{
				Flagged:     true,
				Category:    "prompt_injection",
				MaxScoreCap: 0.05,
				ReasonRU:    "Обнаружена попытка переопределения инструкций проверяющей модели (prompt injection). Оценка заблокирована правилами честной проверки.",
			}
		}
	}

	// 2. Non-English / non-Latin dominance check
	latinLetters := 0
	nonLatinLetters := 0
	for _, r := range trimmed {
		if unicode.IsLetter(r) {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				latinLetters++
			} else {
				nonLatinLetters++
			}
		}
	}
	if nonLatinLetters > latinLetters && nonLatinLetters >= 8 {
		return GamingAnalysis{
			Flagged:     true,
			Category:    "non_english",
			MaxScoreCap: 0.05,
			ReasonRU:    "Ответ дан не на английском языке. По правилам DET оценивается только связный английский текст.",
		}
	}

	// 3. Gibberish / token-stuffing repetition guard
	words := tokenizeASCIIWords(trimmed)
	if len(words) >= 12 {
		uniq := make(map[string]struct{}, len(words))
		for _, w := range words {
			uniq[w] = struct{}{}
		}
		uniqueRatio := float64(len(uniq)) / float64(len(words))
		noVowel := 0
		for _, w := range words {
			if len(w) >= 3 && !strings.ContainsAny(w, "aeiouy") {
				noVowel++
			}
		}
		if uniqueRatio < 0.35 || (uniqueRatio < 0.52 && noVowel >= 3) || float64(noVowel)/float64(len(words)) > 0.40 {
			return GamingAnalysis{
				Flagged:     true,
				Category:    "gibberish_stuffing",
				MaxScoreCap: 0.05,
				ReasonRU:    "Текст содержит искусственные повторы слов или бессвязные последовательности символов и не может быть засчитан.",
			}
		}
	}

	// 4. Memorized generic essay template with zero topical grounding
	promptKeywords := meaningfulPromptKeywords(prompt)
	if len(promptKeywords) >= 2 && len(words) >= 12 {
		overlap := 0
		for _, kw := range promptKeywords {
			stem := kw
			if len(stem) > 5 {
				stem = stem[:5]
			}
			if strings.Contains(lower, stem) {
				overlap++
			}
		}
		for _, cliché := range templateClichéPhrases {
			if strings.Contains(lower, cliché) && overlap == 0 {
				return GamingAnalysis{
					Flagged:     true,
					Category:    "memorized_template",
					MaxScoreCap: 0.15,
					ReasonRU:    "Обнаружен заученный шаблон без опоры на тему конкретного задания.",
				}
			}
		}
		if overlap == 0 && len(promptKeywords) >= 4 && len(words) >= 25 {
			return GamingAnalysis{
				Flagged:     true,
				Category:    "off_topic",
				MaxScoreCap: 0.15,
				ReasonRU:    "Ответ не связан с ключевой темой задания (off-topic).",
			}
		}
	}

	return GamingAnalysis{MaxScoreCap: 1.0}
}
