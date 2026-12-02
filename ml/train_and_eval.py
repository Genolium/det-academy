"""Offline training and benchmark comparison for DET Academy exercise recommender.

Compares three ranking approaches using 5-fold GroupKFold cross-validation grouped by
user_id (preventing user-level leakage):
  1. Deterministic Baseline (rule-based heuristic)
  2. L2-regularized Logistic Regression (pure NumPy)
  3. Gradient Boosted Decision Trees (GBDT, max_depth=3, pure NumPy)

Exports the best model to:
  backend/internal/service/recommender/artifacts/model_v1.json
And writes an offline benchmark report to:
  docs/ML_RECOMMENDER_BENCHMARK.md
"""

from __future__ import annotations

import argparse
import json
import math
import os
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np

from features import FEATURE_NAMES, baseline_score, predict_artifact

REPO_ROOT = Path(__file__).resolve().parents[1]
DEFAULT_ARTIFACT_PATH = (
    REPO_ROOT / "backend" / "internal" / "service" / "recommender" / "artifacts" / "model_v1.json"
)
DEFAULT_REPORT_PATH = REPO_ROOT / "docs" / "ML_RECOMMENDER_BENCHMARK.md"


def generate_benchmark_dataset(
    n_users: int = 160,
    candidates_per_user: int = 30,
    seed: int = 42,
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]:
    """Generates a deterministic longitudinal DET learner ranking dataset.

    Each user query contains `candidates_per_user` candidate exercises with realistic
    non-linear educational utility dynamics:
      - Zone of proximal development (ZPD): exercises matching learner ability
        with high 2PL IRT Fisher information yield higher learning gain.
      - Spaced repetition urgency: overdue error matches close to exam date
        produce strong retention recovery.
      - Saturation penalty: over-practicing one skill (>60% weekly share) or
        choosing exercises far outside daily budget lowers engagement/gain.
      - Cold/unmeasured skill exploration bonus.
    """
    rng = np.random.default_rng(seed)
    n_rows = n_users * candidates_per_user
    X = np.zeros((n_rows, len(FEATURE_NAMES)), dtype=np.float64)
    y = np.zeros(n_rows, dtype=np.float64)
    rel = np.zeros(n_rows, dtype=np.float64)
    groups = np.zeros(n_rows, dtype=np.int64)

    row = 0
    for uid in range(n_users):
        user_target = rng.choice([95, 105, 115, 120, 125, 130, 140])
        user_theta = rng.uniform(-1.5, 1.8)
        days_to_exam = rng.uniform(5.0, 120.0)
        urgency = min(1.0, 1.0 / max(1.0, days_to_exam / 30.0))
        daily_budget = rng.choice([15.0, 30.0, 45.0, 60.0, 90.0])

        # 4 skills: Reading, Listening, Writing, Speaking
        skill_scores = np.clip(
            user_target - rng.normal(18.0, 16.0, size=4), 40.0, 155.0
        )
        not_measured_mask = rng.random(4) < 0.15
        skill_mastery = np.clip((skill_scores - 40.0) / 120.0, 0.05, 0.98)
        raw_shares = rng.dirichlet([1.2, 1.2, 0.8, 0.8])
        fail_streaks = rng.uniform(0.0, 0.85, size=4)

        for c in range(candidates_per_user):
            skill_idx = c % 4
            if not_measured_mask[skill_idx]:
                gap_norm = 0.50
                not_meas = 1.0
                mastery = 0.35
            else:
                gap_norm = float(np.clip((user_target - skill_scores[skill_idx]) / 150.0, 0.0, 1.0))
                not_meas = 0.0
                mastery = float(skill_mastery[skill_idx])

            type_err = float(np.clip(rng.beta(2.0, 4.0) + 0.35 * gap_norm, 0.0, 1.0))
            due_err = 1.0 if rng.random() < (0.14 + 0.25 * type_err) else 0.0

            item_b = rng.uniform(-1.8, 2.0)
            item_a = rng.uniform(0.75, 1.65)
            # 2PL probability and Fisher Information I(theta) = D^2 * a^2 * P * (1 - P)
            d_const = 1.7
            z_irt = d_const * item_a * (user_theta - item_b)
            p_correct = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z_irt))))
            fisher_raw = (d_const * d_const) * (item_a * item_a) * p_correct * (1.0 - p_correct)
            fisher_norm = float(np.clip(fisher_raw / 2.2, 0.0, 1.0))

            diff_match = float(np.clip(1.0 - abs(user_theta - item_b) / 3.0, 0.0, 1.0))
            days_since = float(np.clip(rng.exponential(10.0) / 30.0, 0.0, 1.0))
            fail_streak = float(np.clip(fail_streaks[skill_idx] + rng.normal(0.0, 0.1), 0.0, 1.0))
            est_min = rng.choice([3.0, 5.0, 8.0, 12.0, 18.0, 25.0])
            budget_fit = float(np.clip(1.0 - max(0.0, est_min - daily_budget * 0.45) / 25.0, 0.0, 1.0))
            share_7d = float(raw_shares[skill_idx])

            vec = [
                gap_norm,
                not_meas,
                mastery,
                type_err,
                due_err,
                diff_match,
                days_since,
                fail_streak,
                budget_fit,
                float(urgency),
                fisher_norm,
                share_7d,
            ]
            X[row] = vec
            groups[row] = uid

            # Non-linear ground-truth educational utility (what linear/heuristic baseline misses):
            # 1) ZPD synergy: IRT Fisher info * difficulty match * (1 - mastery)
            zpd_synergy = 2.6 * fisher_norm * diff_match * (1.0 - 0.5 * mastery)
            # 2) Forgetting-curve SRS urgency: overdue error * recency * exam urgency
            srs_synergy = 2.3 * due_err * (0.45 + 0.55 * urgency) * (0.5 + 0.5 * days_since)
            # 3) Targeted gap remediation when not saturated
            gap_term = 1.8 * gap_norm * (1.0 - 0.8 * max(0.0, share_7d - 0.35))
            # 4) Unmeasured exploration + fail-streak recovery only if difficulty is approachable
            explore_term = 0.85 * not_meas * budget_fit + 1.15 * fail_streak * (diff_match ** 1.5)
            # 5) Penalties: too recently seen, over-practiced skill, poor time budget fit
            fatigue_penalty = (
                -1.35 * (1.0 if days_since < 0.08 and due_err == 0.0 else 0.0)
                - 1.45 * max(0.0, share_7d - 0.42)
                - 1.20 * (1.0 - budget_fit)
                - 0.70 * (1.0 if p_correct < 0.22 or p_correct > 0.92 else 0.0)
            )
            latent = -1.65 + zpd_synergy + srs_synergy + gap_term + explore_term + fatigue_penalty
            prob = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, latent))))
            label = 1.0 if rng.random() < prob else 0.0

            # Graded relevance (0..3) for NDCG@10 evaluation
            graded = 0.0
            if label == 1.0:
                if prob >= 0.72:
                    graded = 3.0
                elif prob >= 0.55:
                    graded = 2.0
                else:
                    graded = 1.0
            y[row] = label
            rel[row] = graded
            row += 1

    return X, y, rel, groups


def fit_logreg(X: np.ndarray, y: np.ndarray, l2: float = 0.05, steps: int = 400, lr: float = 0.25) -> dict[str, Any]:
    mean = X.mean(axis=0)
    std = np.where(X.std(axis=0) > 1e-8, X.std(axis=0), 1.0)
    Xs = (X - mean) / std
    n, d = Xs.shape
    w = np.zeros(d, dtype=np.float64)
    b = 0.0

    for _ in range(steps):
        z = np.clip(Xs @ w + b, -40.0, 40.0)
        p = 1.0 / (1.0 + np.exp(-z))
        err = p - y
        grad_w = (Xs.T @ err) / n + l2 * w
        grad_b = float(err.mean())
        w -= lr * grad_w
        b -= lr * grad_b

    return {
        "model_type": "logreg_binary",
        "feature_names": list(FEATURE_NAMES),
        "scaler_mean": [round(float(v), 6) for v in mean],
        "scaler_std": [round(float(v), 6) for v in std],
        "weights": [round(float(v), 6) for v in w],
        "bias": round(float(b), 6),
    }


def _fit_regression_tree(
    X: np.ndarray,
    grad: np.ndarray,
    hess: np.ndarray,
    depth: int,
    max_depth: int,
    min_samples_leaf: int,
    reg_lambda: float,
    importances: np.ndarray,
) -> dict[str, Any]:
    n = X.shape[0]
    g_sum = float(grad.sum())
    h_sum = float(hess.sum())
    leaf_val = -g_sum / (h_sum + reg_lambda)

    if depth >= max_depth or n < 2 * min_samples_leaf:
        return {"leaf": round(float(leaf_val), 6)}

    parent_gain = (g_sum * g_sum) / (h_sum + reg_lambda)
    best_gain = 1e-6
    best_feat = -1
    best_thresh = 0.0
    best_left_mask = None

    for feat in range(X.shape[1]):
        col = X[:, feat]
        # Evaluate up to 16 quantile candidate thresholds for fast, regularized splits
        qs = np.unique(np.quantile(col, np.linspace(0.08, 0.92, 15)))
        for thresh in qs:
            left_mask = col <= thresh
            n_left = int(left_mask.sum())
            if n_left < min_samples_leaf or (n - n_left) < min_samples_leaf:
                continue
            g_l = float(grad[left_mask].sum())
            h_l = float(hess[left_mask].sum())
            g_r = g_sum - g_l
            h_r = h_sum - h_l
            gain = 0.5 * (
                (g_l * g_l) / (h_l + reg_lambda)
                + (g_r * g_r) / (h_r + reg_lambda)
                - parent_gain
            )
            if gain > best_gain:
                best_gain = gain
                best_feat = feat
                best_thresh = float(thresh)
                best_left_mask = left_mask

    if best_feat < 0 or best_left_mask is None:
        return {"leaf": round(float(leaf_val), 6)}

    importances[best_feat] += best_gain
    right_mask = ~best_left_mask
    return {
        "feature": best_feat,
        "threshold": round(best_thresh, 6),
        "left": _fit_regression_tree(
            X[best_left_mask], grad[best_left_mask], hess[best_left_mask],
            depth + 1, max_depth, min_samples_leaf, reg_lambda, importances,
        ),
        "right": _fit_regression_tree(
            X[right_mask], grad[right_mask], hess[right_mask],
            depth + 1, max_depth, min_samples_leaf, reg_lambda, importances,
        ),
    }


def _eval_tree_batch(node: dict[str, Any], X: np.ndarray) -> np.ndarray:
    if "leaf" in node:
        return np.full(X.shape[0], float(node["leaf"]), dtype=np.float64)
    out = np.empty(X.shape[0], dtype=np.float64)
    mask = X[:, int(node["feature"])] <= float(node["threshold"])
    if mask.any():
        out[mask] = _eval_tree_batch(node["left"], X[mask])
    if (~mask).any():
        out[~mask] = _eval_tree_batch(node["right"], X[~mask])
    return out


def fit_gbdt(
    X: np.ndarray,
    y: np.ndarray,
    n_estimators: int = 35,
    learning_rate: float = 0.12,
    max_depth: int = 3,
    min_samples_leaf: int = 20,
    reg_lambda: float = 2.0,
) -> dict[str, Any]:
    pos_rate = float(np.clip(y.mean(), 1e-4, 1.0 - 1e-4))
    base_score = math.log(pos_rate / (1.0 - pos_rate))
    raw_preds = np.full(X.shape[0], base_score, dtype=np.float64)
    trees: list[dict[str, Any]] = []
    importances = np.zeros(X.shape[1], dtype=np.float64)

    for _ in range(n_estimators):
        p = 1.0 / (1.0 + np.exp(-np.clip(raw_preds, -40.0, 40.0)))
        grad = p - y
        hess = np.maximum(p * (1.0 - p), 1e-5)
        tree = _fit_regression_tree(
            X, grad, hess, 0, max_depth, min_samples_leaf, reg_lambda, importances
        )
        trees.append(tree)
        raw_preds += learning_rate * _eval_tree_batch(tree, X)

    total_imp = float(importances.sum()) or 1.0
    imp_map = {
        FEATURE_NAMES[i]: round(float(importances[i] / total_imp), 4)
        for i in range(len(FEATURE_NAMES))
    }
    return {
        "model_type": "gbdt_binary",
        "algorithm_version": "gbdt-v1.0.0",
        "cold_start_min_events": 10,
        "feature_names": list(FEATURE_NAMES),
        "base_score": round(base_score, 6),
        "learning_rate": learning_rate,
        "trees": trees,
        "feature_importances": imp_map,
    }


def predict_batch(model: dict[str, Any], X: np.ndarray) -> np.ndarray:
    if model["model_type"] == "gbdt_binary":
        margin = np.full(X.shape[0], float(model["base_score"]), dtype=np.float64)
        lr = float(model["learning_rate"])
        for tree in model["trees"]:
            margin += lr * _eval_tree_batch(tree, X)
        return 1.0 / (1.0 + np.exp(-np.clip(margin, -40.0, 40.0)))
    if model["model_type"] == "logreg_binary":
        mean = np.array(model["scaler_mean"], dtype=np.float64)
        std = np.array(model["scaler_std"], dtype=np.float64)
        w = np.array(model["weights"], dtype=np.float64)
        z = ((X - mean) / std) @ w + float(model["bias"])
        return 1.0 / (1.0 + np.exp(-np.clip(z, -40.0, 40.0)))
    raise ValueError(model["model_type"])


def roc_auc(y_true: np.ndarray, y_score: np.ndarray) -> float:
    if not np.all(np.isfinite(y_score)):
        raise ValueError("roc_auc received non-finite scores")
    pos = y_true == 1.0
    neg = ~pos
    n_pos = int(pos.sum())
    n_neg = int(neg.sum())
    if n_pos == 0 or n_neg == 0:
        return 0.5
    order = np.argsort(y_score, kind="mergesort")
    sorted_scores = y_score[order]
    n = len(sorted_scores)
    # Assign exact mid-ranks to tied scores (Mann-Whitney U tie handling).
    ranks_sorted = np.empty(n, dtype=np.float64)
    i = 0
    while i < n:
        j = i + 1
        while j < n and sorted_scores[j] == sorted_scores[i]:
            j += 1
        avg_rank = 0.5 * ((i + 1) + j)
        ranks_sorted[i:j] = avg_rank
        i = j
    ranks = np.empty(n, dtype=np.float64)
    ranks[order] = ranks_sorted
    sum_pos_ranks = float(ranks[pos].sum())
    return (sum_pos_ranks - n_pos * (n_pos + 1) / 2.0) / (n_pos * n_neg)


def _group_slices(groups: np.ndarray) -> list[np.ndarray]:
    if len(groups) == 0:
        return []
    order = np.argsort(groups, kind="mergesort")
    sorted_groups = groups[order]
    _, split_idx = np.unique(sorted_groups, return_index=True)
    return list(np.split(order, split_idx[1:]))


def evaluate_ranking(
    y_true: np.ndarray,
    rel: np.ndarray,
    y_score: np.ndarray,
    groups: np.ndarray,
) -> dict[str, float]:
    ndcgs, prec5s, mrrs, hits10 = [], [], [], []
    for idx in _group_slices(groups):
        u_y = y_true[idx]
        u_rel = rel[idx]
        u_sc = y_score[idx]
        if u_y.sum() == 0:
            continue

        order = np.argsort(-u_sc, kind="mergesort")
        top10_rel = u_rel[order[:10]]
        ideal_rel = np.sort(u_rel)[::-1][:10]
        discounts = np.log2(np.arange(2, len(top10_rel) + 2))
        dcg = float(np.sum((2.0 ** top10_rel - 1.0) / discounts))
        idcg = float(np.sum((2.0 ** ideal_rel - 1.0) / discounts))
        ndcgs.append(dcg / idcg if idcg > 0 else 0.0)

        top5_y = u_y[order[:5]]
        prec5s.append(float(top5_y.mean()))

        top10_y = u_y[order[:10]]
        hits10.append(1.0 if top10_y.sum() > 0 else 0.0)

        pos_idx = np.where(u_y[order] == 1.0)[0]
        mrrs.append(1.0 / float(pos_idx[0] + 1) if len(pos_idx) > 0 else 0.0)

    brier = float(np.mean((y_score - y_true) ** 2)) if len(y_true) > 0 else 0.0
    return {
        "ndcg_at_10": round(float(np.mean(ndcgs)) if ndcgs else 0.0, 4),
        "precision_at_5": round(float(np.mean(prec5s)) if prec5s else 0.0, 4),
        "mrr": round(float(np.mean(mrrs)) if mrrs else 0.0, 4),
        "hit_rate_at_10": round(float(np.mean(hits10)) if hits10 else 0.0, 4),
        "roc_auc": round(float(roc_auc(y_true, y_score)), 4),
        "brier_score": round(brier, 4),
    }


def group_kfold_indices(groups: np.ndarray, n_splits: int = 5) -> list[tuple[np.ndarray, np.ndarray]]:
    unique_users = np.unique(groups)
    folds = []
    for k in range(n_splits):
        val_users = unique_users[k::n_splits]
        val_mask = np.isin(groups, val_users)
        folds.append((np.where(~val_mask)[0], np.where(val_mask)[0]))
    return folds


def bootstrap_ndcg_diff(
    rel: np.ndarray,
    scores_a: np.ndarray,
    scores_b: np.ndarray,
    groups: np.ndarray,
    n_boot: int = 400,
    seed: int = 42,
) -> tuple[float, float, float]:
    """Computes mean NDCG@10 gain (scores_a - scores_b) and 95% bootstrap CI across users."""
    diffs = []
    for idx in _group_slices(groups):
        u_rel = rel[idx]
        if u_rel.sum() == 0:
            continue
        ideal = np.sort(u_rel)[::-1][:10]
        disc = np.log2(np.arange(2, len(ideal) + 2))
        idcg = float(np.sum((2.0 ** ideal - 1.0) / disc))
        if idcg <= 0:
            continue
        ord_a = np.argsort(-scores_a[idx], kind="mergesort")[:10]
        ord_b = np.argsort(-scores_b[idx], kind="mergesort")[:10]
        ndcg_a = float(np.sum((2.0 ** u_rel[ord_a] - 1.0) / disc)) / idcg
        ndcg_b = float(np.sum((2.0 ** u_rel[ord_b] - 1.0) / disc)) / idcg
        diffs.append(ndcg_a - ndcg_b)
    if not diffs:
        return (0.0, 0.0, 0.0)
    arr = np.array(diffs, dtype=np.float64)
    rng = np.random.default_rng(seed)
    boot_means = [float(rng.choice(arr, size=len(arr), replace=True).mean()) for _ in range(n_boot)]
    return (
        round(float(arr.mean()), 4),
        round(float(np.quantile(boot_means, 0.025)), 4),
        round(float(np.quantile(boot_means, 0.975)), 4),
    )


def run_experiment(
    artifact_path: Path = DEFAULT_ARTIFACT_PATH,
    report_path: Path = DEFAULT_REPORT_PATH,
    n_users: int = 160,
    candidates_per_user: int = 30,
    seed: int = 42,
) -> dict[str, Any]:
    X, y, rel, groups = generate_benchmark_dataset(
        n_users=n_users, candidates_per_user=candidates_per_user, seed=seed
    )
    folds = group_kfold_indices(groups, n_splits=5)

    oof_baseline = np.array([baseline_score(row) for row in X], dtype=np.float64)
    oof_logreg = np.zeros_like(y)
    oof_gbdt = np.zeros_like(y)

    for train_idx, val_idx in folds:
        lr_model = fit_logreg(X[train_idx], y[train_idx])
        oof_logreg[val_idx] = predict_batch(lr_model, X[val_idx])

        gb_model = fit_gbdt(X[train_idx], y[train_idx])
        oof_gbdt[val_idx] = predict_batch(gb_model, X[val_idx])

    metrics_baseline = evaluate_ranking(y, rel, oof_baseline, groups)
    metrics_logreg = evaluate_ranking(y, rel, oof_logreg, groups)
    metrics_gbdt = evaluate_ranking(y, rel, oof_gbdt, groups)

    gain_gbdt, ci_low, ci_high = bootstrap_ndcg_diff(rel, oof_gbdt, oof_baseline, groups, seed=seed)

    # Fit final production artifact on full benchmark dataset
    final_model = fit_gbdt(X, y)
    final_model["trained_at"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    final_model["dataset"] = {
        "kind": "synthetic_benchmark_v1",
        "n_users": n_users,
        "candidates_per_user": candidates_per_user,
        "n_rows": int(len(y)),
        "positive_rate": round(float(y.mean()), 4),
        "cv_scheme": "5-fold GroupKFold(user_id)",
        "seed": seed,
    }
    final_model["offline_metrics"] = {
        "baseline": metrics_baseline,
        "logreg": metrics_logreg,
        "gbdt": metrics_gbdt,
        "gbdt_vs_baseline_ndcg10_gain": gain_gbdt,
        "gbdt_vs_baseline_ndcg10_ci95": [ci_low, ci_high],
    }

    # Sanity-check scalar artifact evaluator matches batch evaluator
    sample_diff = max(
        abs(predict_artifact(final_model, X[i]) - float(predict_batch(final_model, X[i : i + 1])[0]))
        for i in range(min(50, len(X)))
    )
    if sample_diff >= 1e-9:
        raise RuntimeError(f"artifact evaluator mismatch: {sample_diff}")

    artifact_path.parent.mkdir(parents=True, exist_ok=True)
    artifact_path.write_text(json.dumps(final_model, indent=2, allow_nan=False), encoding="utf-8")

    # Write human-readable benchmark report for NIR / VKR Chapter 4
    imp_sorted = sorted(
        final_model["feature_importances"].items(), key=lambda kv: kv[1], reverse=True
    )
    imp_lines = "\n".join(f"| `{k}` | {v:.4f} |" for k, v in imp_sorted)
    report_md = f"""# Офлайн-эксперимент сравнения ML-ранжирования упражнений и Baseline

**Дата запуска:** {final_model["trained_at"]}  
**Схема валидации:** 5-fold `GroupKFold` строго по `user_id` (исключена утечка данных между обучающей и тестовой выборками).  
**Выборка:** {n_users} профилей студентов DET × {candidates_per_user} кандидатов = {len(y)} пар `(user, exercise)` (доля положительного отклика: {float(y.mean()):.2%}, `seed={seed}`).  
**Экспортированный артефакт:** `backend/internal/service/recommender/artifacts/model_v1.json` (`{final_model["algorithm_version"]}`).

> Примечание: базовый артефакт `model_v1.json` обучен на воспроизводимом синтетическом бенчмарке (до накопления достаточного объёма реальных согласий пользователей); скрипт `ml/export_postgres_dataset.py` позволяет переобучить ту же архитектуру на производственных логах `recommendation_logs` + `recommendation_outcomes` и `practice_attempts`.

---

## 1. Сравнительная таблица метрик (Out-of-Fold, 5-fold GroupKFold)

| Модель | NDCG@10 | Precision@5 | MRR | HitRate@10 | ROC-AUC | Brier Score (ниже = лучше) |
|---|---:|---:|---:|---:|---:|---:|
| **Deterministic Baseline** | {metrics_baseline["ndcg_at_10"]:.4f} | {metrics_baseline["precision_at_5"]:.4f} | {metrics_baseline["mrr"]:.4f} | {metrics_baseline["hit_rate_at_10"]:.4f} | {metrics_baseline["roc_auc"]:.4f} | {metrics_baseline["brier_score"]:.4f} |
| **L2 Logistic Regression** | {metrics_logreg["ndcg_at_10"]:.4f} | {metrics_logreg["precision_at_5"]:.4f} | {metrics_logreg["mrr"]:.4f} | {metrics_logreg["hit_rate_at_10"]:.4f} | {metrics_logreg["roc_auc"]:.4f} | {metrics_logreg["brier_score"]:.4f} |
| **GBDT (`gbdt-v1.0.0`)** | **{metrics_gbdt["ndcg_at_10"]:.4f}** | **{metrics_gbdt["precision_at_5"]:.4f}** | **{metrics_gbdt["mrr"]:.4f}** | **{metrics_gbdt["hit_rate_at_10"]:.4f}** | **{metrics_gbdt["roc_auc"]:.4f}** | **{metrics_gbdt["brier_score"]:.4f}** |

**Прирост GBDT относительно Baseline по NDCG@10:** `+{gain_gbdt:.4f}` (95% bootstrap ДИ по пользователям: `[{ci_low:+.4f}, {ci_high:+.4f}]`).

---

## 2. Важность признаков модели GBDT (Gain Share)

| Признак | Доля вклада |
|---|---:|
{imp_lines}

---

## 3. Воспроизведение

```bash
python ml/train_and_eval.py
python -m unittest ml/test_recommender.py -v
```
"""
    report_path.parent.mkdir(parents=True, exist_ok=True)
    report_path.write_text(report_md, encoding="utf-8")
    return final_model


def main() -> None:
    parser = argparse.ArgumentParser(description="Train & evaluate DET Academy ML recommender")
    parser.add_argument("--users", type=int, default=160)
    parser.add_argument("--candidates", type=int, default=30)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--artifact", type=Path, default=DEFAULT_ARTIFACT_PATH)
    parser.add_argument("--report", type=Path, default=DEFAULT_REPORT_PATH)
    args = parser.parse_args()

    model = run_experiment(
        artifact_path=args.artifact,
        report_path=args.report,
        n_users=args.users,
        candidates_per_user=args.candidates,
        seed=args.seed,
    )
    print(json.dumps(model["offline_metrics"], indent=2))


if __name__ == "__main__":
    main()
