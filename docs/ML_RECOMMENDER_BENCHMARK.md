# Офлайн-эксперимент сравнения ML-ранжирования упражнений и Baseline

**Дата запуска:** 2026-11-27T12:11:33Z  
**Схема валидации:** 5-fold `GroupKFold` строго по `user_id` (исключена утечка данных между обучающей и тестовой выборками).  
**Выборка:** 160 профилей студентов DET × 30 кандидатов = 4800 пар `(user, exercise)` (доля положительного отклика: 31.02%, `seed=42`).  
**Экспортированный артефакт:** `backend/internal/service/recommender/artifacts/model_v1.json` (`gbdt-v1.0.0`).

> Примечание: базовый артефакт `model_v1.json` обучен на воспроизводимом синтетическом бенчмарке (до накопления достаточного объёма реальных согласий пользователей); скрипт `ml/export_postgres_dataset.py` позволяет переобучить ту же архитектуру на производственных логах `recommendation_logs` + `recommendation_outcomes` и `practice_attempts`.

---

## 1. Сравнительная таблица метрик (Out-of-Fold, 5-fold GroupKFold)

| Модель | NDCG@10 | Precision@5 | MRR | HitRate@10 | ROC-AUC | Brier Score (ниже = лучше) |
|---|---:|---:|---:|---:|---:|---:|
| **Deterministic Baseline** | 0.6859 | 0.5825 | 0.8371 | 1.0000 | 0.7173 | 0.1879 |
| **L2 Logistic Regression** | 0.7742 | 0.6387 | 0.8639 | 1.0000 | 0.7657 | 0.1726 |
| **GBDT (`gbdt-v1.0.0`)** | **0.7724** | **0.6288** | **0.8703** | **1.0000** | **0.7679** | **0.1718** |

**Прирост GBDT относительно Baseline по NDCG@10:** `+0.0865` (95% bootstrap ДИ по пользователям: `[+0.0652, +0.1126]`).

---

## 2. Важность признаков модели GBDT (Gain Share)

| Признак | Доля вклада |
|---|---:|
| `difficulty_match` | 0.2831 |
| `due_error_match` | 0.2129 |
| `irt_fisher_info` | 0.1343 |
| `skill_not_measured` | 0.1295 |
| `days_since_seen_norm` | 0.0902 |
| `skill_gap_norm` | 0.0393 |
| `user_skill_mastery` | 0.0379 |
| `recent_fail_streak` | 0.0236 |
| `exam_urgency` | 0.0187 |
| `time_budget_fit` | 0.0181 |
| `skill_share_7d` | 0.0102 |
| `type_error_rate` | 0.0022 |

---

## 3. Воспроизведение

```bash
python ml/train_and_eval.py
python -m unittest ml/test_recommender.py -v
```
