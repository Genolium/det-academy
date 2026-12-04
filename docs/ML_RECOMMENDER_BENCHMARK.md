# Экспериментальная оценка ML-рекомендателя DET Academy

**Дата обучения:** 2026-12-04T19:05:34Z  
**Продакшен-модель:** `lgbm-lambdarank-v2.0.0` (`LightGBM (LambdaRank)`, `gbdt_ranker`)  
**Схема валидации:** 5-fold `GroupKFold` строго по `user_id` (исключена утечка пользователей между фолдами).  
**Основной датасет:** Real PostgreSQL (131 users, 4178 events), доля положительного отклика: 47.82%.

---

## 1. Сравнение 6 моделей на основном датасете (Out-of-Fold)

| Модель | NDCG@10 | Precision@5 | MRR | HitRate@10 | ROC-AUC | Brier Score (ниже = лучше) |
|---|---:|---:|---:|---:|---:|---:|
| Deterministic Baseline | 0.6146 | 0.6835 | 0.8131 | 1.0000 | 0.6066 | 0.2403 |
| L2 Logistic Regression | 0.6910 | 0.7874 | 0.9180 | 1.0000 | 0.7837 | 0.1879 |
| NumPy GBDT (Logloss) | 0.7131 | 0.8094 | 0.9259 | 1.0000 | 0.8106 | 0.1742 |
| NumPy LambdaRank GBDT | 0.7271 | 0.7780 | 0.8889 | 1.0000 | 0.7861 | 0.1921 |
| **LightGBM (LambdaRank) (production)** | 0.7494 | 0.7953 | 0.9016 | 1.0000 | 0.7827 | 0.1991 |
| CatBoost (YetiRank) | 0.7684 | 0.8283 | 0.9390 | 1.0000 | 0.7772 | 0.1908 |

**Прирост `LightGBM (LambdaRank)` относительно Baseline по NDCG@10:** `+0.1349` (95% bootstrap ДИ по пользователям: `[+0.1027, +0.1680]`).

---

## 2. Ablation Study (вклад групп признаков в NDCG@10)

| Отключённый блок признаков | NDCG@10 | Δ NDCG@10 | Δ MRR | Δ ROC-AUC |
|---|---:|---:|---:|---:|
| Без `IRT & Fisher Info` (difficulty_match, irt_fisher_info) | 0.7398 | -0.0096 | -0.0050 | -0.0022 |
| Без `SRS & Error Notebook` (type_error_rate, due_error_match, days_since_seen_norm, recent_fail_streak) | 0.7262 | -0.0232 | +0.0208 | -0.1207 |
| Без `Skill Gap & Mastery` (skill_gap_norm, skill_not_measured, user_skill_mastery) | 0.7365 | -0.0129 | +0.0190 | +0.0091 |
| Без `Budget, Urgency & Diversity` (time_budget_fit, exam_urgency, skill_share_7d) | 0.7422 | -0.0072 | +0.0295 | -0.0087 |

---

## 3. Интерпретация признаков: SHAP и Gain Share

| Признак | mean(\|SHAP\|) | Gain Share |
|---|---:|---:|
| `type_error_rate` | 0.37621 | 0.1880 |
| `days_since_seen_norm` | 0.31359 | 0.2175 |
| `user_skill_mastery` | 0.14467 | 0.2027 |
| `recent_fail_streak` | 0.08528 | 0.0304 |
| `skill_share_7d` | 0.07454 | 0.1230 |
| `due_error_match` | 0.06467 | 0.0792 |
| `difficulty_match` | 0.05181 | 0.0568 |
| `irt_fisher_info` | 0.04768 | 0.0617 |
| `exam_urgency` | 0.02918 | 0.0393 |
| `skill_not_measured` | 0.00072 | 0.0009 |
| `skill_gap_norm` | 0.00052 | 0.0005 |
| `time_budget_fit` | 0.00000 | 0.0000 |

---

## 4. Synthetic Pre-Train / Sanity Benchmark (ZPD + SRS, 160 users × 30 candidates = 4800 pairs)

> Синтетический бенчмарк используется исключительно как sanity check нелинейного ранжирования и cold-start fallback; основным доказательством качества служат реальные хронологические логи PostgreSQL в разделе 1.

| Модель | NDCG@10 | Precision@5 | MRR | HitRate@10 | ROC-AUC | Brier Score (ниже = лучше) |
|---|---:|---:|---:|---:|---:|---:|
| Deterministic Baseline | 0.6859 | 0.5825 | 0.8371 | 1.0000 | 0.7173 | 0.1879 |
| L2 Logistic Regression | 0.7742 | 0.6387 | 0.8639 | 1.0000 | 0.7657 | 0.1726 |
| **NumPy GBDT (Logloss) (production)** | 0.7735 | 0.6250 | 0.8801 | 1.0000 | 0.7666 | 0.1723 |
| NumPy LambdaRank GBDT | 0.7727 | 0.6375 | 0.8784 | 1.0000 | 0.7619 | 0.1794 |
| LightGBM (LambdaRank) | 0.7733 | 0.6487 | 0.8719 | 1.0000 | 0.7661 | 0.1745 |
| CatBoost (YetiRank) | 0.7843 | 0.6375 | 0.8842 | 1.0000 | 0.7692 | 0.2049 |

**Прирост на синтетике (`NumPy GBDT (Logloss)` vs Baseline):** `+0.0875` (`[+0.0650, +0.1095]`).

---

## 5. Графики и воспроизведение

- Сравнение моделей: `docs/figures/model_comparison.png`

- Ablation Study: `docs/figures/ablation_ndcg10.png`

- SHAP Summary: `docs/figures/shap_summary.png`


```bash

python ml/export_postgres_dataset.py --mode interactions --output ml/data/real_interactions.json

python ml/train_and_eval.py --input ml/data/real_interactions.json

python -m pytest ml/ -v

```
