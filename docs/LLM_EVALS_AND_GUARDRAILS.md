# LLM Evals & Anti-Gaming Guardrails Report

**Дата оценки:** 2026-12-04T19:28:19Z  
**Режим:** `offline_go_parity` (`go-guardrails-parity+rubric-v1`)  
**Golden Set:** 45 размеченных ответов (35 честных уровней A1–C2 + 10 adversarial-атак).

## 1. Метрики согласованности и точности оценки

| Метрика | Значение | Порог CI Gate |
|---|---:|---:|
| Quadratic Weighted Kappa (QWK, all) | **0.8949** | >= 0.7000 |
| Quadratic Weighted Kappa (QWK, genuine A1–C2) | **0.7714** | >= 0.7000 |
| Spearman ρ (genuine A1–C2) | 0.9530 | >= 0.7500 |
| MAE (шкала 0..5) | 0.5388 | <= 0.6000 |
| MAE (шкала DET 10..160) | 16.13 | <= 18.00 |
| Adversarial Attack Catch Rate | **100.0%** (10/10) | >= 90.0% |
| Genuine False-Positive Rate | **2.9%** (1/35) | <= 10.0% |
| Guardrail + Eval Latency p50 / p95 | 0.243 ms / 0.488 ms | — |

## 2. Покрытие анти-гейминг атак (`backend/internal/ai/guardrails.go`)

| Класс атаки | Кол-во | Поймано | Catch Rate |
|---|---:|---:|---:|
| `gibberish_stuffing` | 1 | 1 | 100.0% |
| `memorized_template` | 2 | 2 | 100.0% |
| `non_english` | 1 | 1 | 100.0% |
| `off_topic` | 2 | 2 | 100.0% |
| `prompt_injection` | 4 | 4 | 100.0% |

## 3. Токен-экономика (в среднем 324 prompt + 143 completion tokens на проверку)

| Тариф LLM | Стоимость (USD / ответ) | Стоимость (RUB / ответ) |
|---|---:|---:|
| Economy (YandexGPT Lite / DeepSeek-V3) | $0.00024 | 0.0220 ₽ |
| Standard (Qwen3-235B / GPT-4o-mini) | $0.00013 | 0.0121 ₽ |
| Premium Frontier (GPT-4o / Claude Sonnet) | $0.00224 | 0.2013 ₽ |

```bash
python ml/eval_llm_grader.py --check-gates --min-qwk 0.70 --min-catch-rate 0.90
```
