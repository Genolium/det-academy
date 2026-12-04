"""Offline training, ranking-loss comparison, ablation study, SHAP, and parity export
for the DET Academy exercise recommender.

Supports both:
  1. Real anonymized PostgreSQL learner interactions (`--input ml/data/real_interactions.json`)
  2. Reproducible synthetic ZPD/SRS pre-train & sanity benchmark (`--synthetic` or default test path)

Compares 6 rankers under strict 5-fold GroupKFold grouped by user_id (zero leakage):
  1. Deterministic Baseline (Go rule heuristic mirror)
  2. L2 Logistic Regression (NumPy)
  3. Pure-NumPy GBDT (Binary Logloss)
  4. Pure-NumPy LambdaRank GBDT (pairwise NDCG@10 ranking objective)
  5. LightGBM (LambdaRank / Binary, exported to portable JSON tree schema)
  6. CatBoost (YetiRank / Logloss, offline comparison benchmark)

Outputs:
  - Portable JSON model artifact: `backend/internal/service/recommender/artifacts/model_v1.json`
  - Python<->Go IEEE-754 parity vectors: `backend/internal/service/recommender/artifacts/parity_vectors.json`
  - Publication charts (`docs/figures/model_comparison.png`, `ablation_ndcg10.png`, `shap_summary.png`)
  - Benchmark & ablation report: `docs/ML_RECOMMENDER_BENCHMARK.md`
"""

from __future__ import annotations

import argparse
import json
import math
import sys
import tempfile
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np

from features import FEATURE_NAMES, baseline_score, predict_artifact
from track_experiment import log_experiment_run

REPO_ROOT = Path(__file__).resolve().parents[1]
DEFAULT_ARTIFACT_PATH = (
    REPO_ROOT / "backend" / "internal" / "service" / "recommender" / "artifacts" / "model_v1.json"
)
DEFAULT_PARITY_PATH = (
    REPO_ROOT / "backend" / "internal" / "service" / "recommender" / "artifacts" / "parity_vectors.json"
)
DEFAULT_REPORT_PATH = REPO_ROOT / "docs" / "ML_RECOMMENDER_BENCHMARK.md"
DEFAULT_FIGURES_DIR = REPO_ROOT / "docs" / "figures"

FEATURE_GROUPS: dict[str, list[str]] = {
    "IRT & Fisher Info": ["difficulty_match", "irt_fisher_info"],
    "SRS & Error Notebook": [
        "type_error_rate",
        "due_error_match",
        "days_since_seen_norm",
        "recent_fail_streak",
    ],
    "Skill Gap & Mastery": ["skill_gap_norm", "skill_not_measured", "user_skill_mastery"],
    "Budget, Urgency & Diversity": ["time_budget_fit", "exam_urgency", "skill_share_7d"],
}


def load_real_interactions(
    input_path: Path,
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray, dict[str, Any]]:
    """Loads leakage-free anonymized interactions exported by export_postgres_dataset.py."""
    raw = json.loads(input_path.read_text(encoding="utf-8"))
    rows = raw.get("rows") or []
    if not rows:
        raise ValueError(f"dataset {input_path} contains zero rows")

    X = np.array([r["features"] for r in rows], dtype=np.float64)
    y = np.array([float(r["y"]) for r in rows], dtype=np.float64)
    rel = np.array([float(r.get("rel", r["y"])) for r in rows], dtype=np.float64)
    groups = np.array([int(r["group_id"]) for r in rows], dtype=np.int64)
    if not (np.all(np.isfinite(X)) and np.all(np.isfinite(y)) and np.all(np.isfinite(rel))):
        raise ValueError(f"non-finite values in dataset {input_path}")
    if X.shape[1] != len(FEATURE_NAMES):
        raise ValueError(f"expected {len(FEATURE_NAMES)} features, got {X.shape[1]}")
    meta = {
        "kind": "real_postgresql_interactions_v1",
        "source_file": input_path.name,
        "db_totals": raw.get("db_totals", {}),
        "summary": raw.get("summary", {}),
        "n_rows": int(len(y)),
        "n_users": int(len(np.unique(groups))),
    }
    return X, y, rel, groups, meta


def generate_benchmark_dataset(
    n_users: int = 160,
    candidates_per_user: int = 30,
    seed: int = 42,
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]:
    """Generates a deterministic synthetic DET pre-train / sanity benchmark dataset."""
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

        skill_scores = np.clip(user_target - rng.normal(18.0, 16.0, size=4), 40.0, 155.0)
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

            X[row] = [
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
            groups[row] = uid

            zpd_synergy = 2.6 * fisher_norm * diff_match * (1.0 - 0.5 * mastery)
            srs_synergy = 2.3 * due_err * (0.45 + 0.55 * urgency) * (0.5 + 0.5 * days_since)
            gap_term = 1.8 * gap_norm * (1.0 - 0.8 * max(0.0, share_7d - 0.35))
            explore_term = 0.85 * not_meas * budget_fit + 1.15 * fail_streak * (diff_match ** 1.5)
            fatigue_penalty = (
                -1.35 * (1.0 if days_since < 0.08 and due_err == 0.0 else 0.0)
                - 1.45 * max(0.0, share_7d - 0.42)
                - 1.20 * (1.0 - budget_fit)
                - 0.70 * (1.0 if p_correct < 0.22 or p_correct > 0.92 else 0.0)
            )
            latent = -1.65 + zpd_synergy + srs_synergy + gap_term + explore_term + fatigue_penalty
            prob = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, latent))))
            label = 1.0 if rng.random() < prob else 0.0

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
    raw_std = X.std(axis=0)
    std = np.where(raw_std > 1e-8, raw_std, 1.0)
    Xs = (X - mean) / std
    n, d = Xs.shape
    w = np.zeros(d, dtype=np.float64)
    b = 0.0

    for _ in range(steps):
        z = np.clip(Xs @ w + b, -35.0, 35.0)
        p = 1.0 / (1.0 + np.exp(-z))
        err = p - y
        grad_w = (Xs.T @ err) / n + l2 * w
        grad_b = float(err.mean())
        w -= lr * grad_w
        b -= lr * grad_b

    return {
        "model_type": "logreg_binary",
        "feature_names": list(FEATURE_NAMES),
        "scaler_mean": [round(float(v), 8) for v in mean],
        "scaler_std": [round(float(v), 8) for v in std],
        "weights": [round(float(v), 8) for v in w],
        "bias": round(float(b), 8),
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
        return {"leaf": round(float(leaf_val), 8)}

    parent_gain = (g_sum * g_sum) / (h_sum + reg_lambda)
    best_gain = 1e-6
    best_feat = -1
    best_thresh = 0.0
    best_left_mask = None

    for feat in range(X.shape[1]):
        col = X[:, feat]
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
        return {"leaf": round(float(leaf_val), 8)}

    importances[best_feat] += best_gain
    right_mask = ~best_left_mask
    return {
        "feature": best_feat,
        "threshold": round(best_thresh, 8),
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
    n_estimators: int = 40,
    learning_rate: float = 0.10,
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
        p = 1.0 / (1.0 + np.exp(-np.clip(raw_preds, -35.0, 35.0)))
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
        "algorithm_version": "numpy-gbdt-v1.0.0",
        "cold_start_min_events": 10,
        "feature_names": list(FEATURE_NAMES),
        "base_score": round(base_score, 8),
        "learning_rate": learning_rate,
        "trees": trees,
        "feature_importances": imp_map,
    }


def fit_lambdarank_gbdt(
    X: np.ndarray,
    rel: np.ndarray,
    groups: np.ndarray,
    n_estimators: int = 45,
    learning_rate: float = 0.12,
    max_depth: int = 3,
    min_samples_leaf: int = 16,
    reg_lambda: float = 3.0,
    sigma: float = 1.0,
) -> dict[str, Any]:
    """Pure-NumPy LambdaRank GBDT directly optimizing per-user NDCG@10."""
    raw_preds = np.zeros(X.shape[0], dtype=np.float64)
    trees: list[dict[str, Any]] = []
    importances = np.zeros(X.shape[1], dtype=np.float64)
    user_slices = _group_slices(groups)

    for _ in range(n_estimators):
        grad = np.zeros(X.shape[0], dtype=np.float64)
        hess = np.full(X.shape[0], 1e-4, dtype=np.float64)

        for idx in user_slices:
            u_rel = rel[idx]
            if len(idx) < 2 or np.all(u_rel == u_rel[0]):
                continue
            u_scores = raw_preds[idx]
            order = np.argsort(-u_scores, kind="mergesort")
            ranks = np.empty_like(order, dtype=np.float64)
            ranks[order] = np.arange(len(idx), dtype=np.float64)

            ideal = np.sort(u_rel)[::-1][:10]
            disc_ideal = np.log2(np.arange(2, len(ideal) + 2))
            idcg = float(np.sum((2.0 ** ideal - 1.0) / disc_ideal))
            if idcg <= 0.0:
                continue

            gains = (2.0 ** u_rel) - 1.0
            discounts = 1.0 / np.log2(ranks + 2.0)

            diff_rel = u_rel[:, None] - u_rel[None, :]
            pair_mask = diff_rel > 0
            if not np.any(pair_mask):
                continue

            score_diff = np.clip(u_scores[:, None] - u_scores[None, :], -35.0, 35.0)
            rho = 1.0 / (1.0 + np.exp(sigma * score_diff))
            delta_ndcg = np.abs(
                (gains[:, None] - gains[None, :]) * (discounts[:, None] - discounts[None, :])
            ) / idcg

            lam = -sigma * rho * delta_ndcg * pair_mask
            h_pair = (sigma * sigma) * rho * (1.0 - rho) * delta_ndcg * pair_mask

            u_grad = lam.sum(axis=1) - lam.sum(axis=0)
            u_hess = np.maximum(h_pair.sum(axis=1) + h_pair.sum(axis=0), 1e-4)
            grad[idx] += u_grad
            hess[idx] += u_hess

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
        "model_type": "gbdt_ranker",
        "algorithm_version": "numpy-lambdarank-v1",
        "cold_start_min_events": 10,
        "feature_names": list(FEATURE_NAMES),
        "base_score": 0.0,
        "learning_rate": learning_rate,
        "trees": trees,
        "feature_importances": imp_map,
    }


def _convert_lgbm_node(node: dict[str, Any]) -> dict[str, Any]:
    if "leaf_value" in node:
        return {"leaf": round(float(node["leaf_value"]), 9)}
    return {
        "feature": int(node["split_feature"]),
        "threshold": round(float(node["threshold"]), 9),
        "left": _convert_lgbm_node(node["left_child"]),
        "right": _convert_lgbm_node(node["right_child"]),
    }


def _query_counts_sorted(groups: np.ndarray) -> tuple[np.ndarray, np.ndarray, list[int]]:
    order = np.argsort(groups, kind="mergesort")
    sorted_g = groups[order]
    _, counts = np.unique(sorted_g, return_counts=True)
    return order, sorted_g, counts.tolist()


def fit_lightgbm_ranker(
    X: np.ndarray,
    rel: np.ndarray,
    groups: np.ndarray,
    *,
    objective: str = "lambdarank",
    n_estimators: int = 55,
    learning_rate: float = 0.08,
    max_depth: int = 4,
    num_leaves: int = 12,
    min_child_samples: int = 16,
    reg_lambda: float = 2.0,
    seed: int = 42,
) -> tuple[dict[str, Any], Any]:
    import lightgbm as lgb  # type: ignore

    order, _, q_groups = _query_counts_sorted(groups)
    X_ord = X[order]
    rel_ord = np.rint(rel[order]).astype(np.int32)

    if objective == "lambdarank":
        model = lgb.LGBMRanker(
            objective="lambdarank",
            metric="ndcg",
            ndcg_eval_at=[10],
            n_estimators=n_estimators,
            learning_rate=learning_rate,
            max_depth=max_depth,
            num_leaves=num_leaves,
            min_child_samples=min_child_samples,
            reg_lambda=reg_lambda,
            subsample=0.9,
            colsample_bytree=0.9,
            random_state=seed,
            verbose=-1,
        )
        model.fit(X_ord, rel_ord, group=q_groups)
        model_type = "gbdt_ranker"
        alg_ver = "lgbm-lambdarank-v2.0.0"
    else:
        y_bin = (rel_ord > 0).astype(np.int32)
        model = lgb.LGBMClassifier(
            n_estimators=n_estimators,
            learning_rate=learning_rate,
            max_depth=max_depth,
            num_leaves=num_leaves,
            min_child_samples=min_child_samples,
            reg_lambda=reg_lambda,
            subsample=0.9,
            colsample_bytree=0.9,
            random_state=seed,
            verbose=-1,
        )
        model.fit(X_ord, y_bin)
        model_type = "gbdt_binary"
        alg_ver = "lgbm-binary-v2.0.0"

    dump = model.booster_.dump_model()
    trees = [_convert_lgbm_node(t["tree_structure"]) for t in dump["tree_info"]]
    gains = model.booster_.feature_importance(importance_type="gain").astype(np.float64)
    tot = float(gains.sum()) or 1.0
    imp_map = {FEATURE_NAMES[i]: round(float(gains[i] / tot), 4) for i in range(len(FEATURE_NAMES))}

    artifact = {
        "model_type": model_type,
        "algorithm_version": alg_ver,
        "cold_start_min_events": 10,
        "feature_names": list(FEATURE_NAMES),
        "base_score": 0.0,
        "learning_rate": 1.0,  # LightGBM dump_model leaf_value already embeds shrinkage
        "trees": trees,
        "feature_importances": imp_map,
    }
    return artifact, model


def fit_catboost_ranker(
    X: np.ndarray,
    y: np.ndarray,
    rel: np.ndarray,
    groups: np.ndarray,
    *,
    iterations: int = 120,
    depth: int = 4,
    learning_rate: float = 0.08,
    seed: int = 42,
) -> np.ndarray:
    """Fits CatBoost YetiRank (for offline comparison) on training indices and returns predictor."""
    from catboost import CatBoostRanker, Pool  # type: ignore

    order, sorted_g, _ = _query_counts_sorted(groups)
    X_ord = X[order]
    rel_ord = rel[order]
    pool = Pool(data=X_ord, label=rel_ord, group_id=sorted_g.astype(np.int64))
    cb = CatBoostRanker(
        loss_function="YetiRank",
        iterations=iterations,
        depth=depth,
        learning_rate=learning_rate,
        random_seed=seed,
        verbose=False,
    )
    cb.fit(pool)
    return cb


def predict_batch(model: dict[str, Any], X: np.ndarray) -> np.ndarray:
    m_type = model["model_type"]
    if m_type in ("gbdt_binary", "gbdt_ranker"):
        margin = np.full(X.shape[0], float(model["base_score"]), dtype=np.float64)
        lr = float(model["learning_rate"])
        for tree in model["trees"]:
            margin += lr * _eval_tree_batch(tree, X)
        return 1.0 / (1.0 + np.exp(-np.clip(margin, -35.0, 35.0)))
    if m_type == "logreg_binary":
        mean = np.array(model.get("scaler_mean") or [0.0] * X.shape[1], dtype=np.float64)
        std = np.array(model.get("scaler_std") or [1.0] * X.shape[1], dtype=np.float64)
        std = np.where(np.abs(std) > 1e-12, std, 1.0)
        w = np.array(model["weights"], dtype=np.float64)
        z = ((X - mean) / std) @ w + float(model["bias"])
        return 1.0 / (1.0 + np.exp(-np.clip(z, -35.0, 35.0)))
    raise ValueError(m_type)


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
        if u_y.sum() == 0 or np.all(u_y == u_y[0]):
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
        train_idx = np.where(~val_mask)[0]
        val_idx = np.where(val_mask)[0]
        if len(train_idx) > 0 and len(val_idx) > 0:
            folds.append((train_idx, val_idx))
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
        if len(u_rel) < 2 or u_rel.sum() == 0 or np.all(u_rel == u_rel[0]):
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


def _compute_drift_reference(X: np.ndarray, scores: np.ndarray, n_bins: int = 10) -> dict[str, Any]:
    def _quant_profile(arr: np.ndarray) -> dict[str, Any]:
        qs = np.quantile(arr, np.linspace(0.0, 1.0, n_bins + 1))
        edges = qs.tolist()
        edges[0] = float(edges[0]) - 1e-6
        edges[-1] = float(edges[-1]) + 1e-6
        # Ensure strictly non-decreasing bin edges
        for k in range(1, len(edges)):
            if edges[k] <= edges[k - 1]:
                edges[k] = edges[k - 1] + 1e-6
        hist, _ = np.histogram(arr, bins=np.array(edges, dtype=np.float64))
        props = np.maximum(hist.astype(np.float64) / max(1, int(hist.sum())), 1e-4)
        props = props / props.sum()
        return {
            "bin_edges": [round(float(v), 6) for v in edges],
            "expected_proportions": [round(float(v), 6) for v in props],
            "mean": round(float(arr.mean()), 6),
            "std": round(float(arr.std()), 6),
        }

    return {
        "n_reference_rows": int(X.shape[0]),
        "features": {FEATURE_NAMES[i]: _quant_profile(X[:, i]) for i in range(X.shape[1])},
        "score": _quant_profile(scores),
    }


def _compute_ablation_study(
    X: np.ndarray,
    y: np.ndarray,
    rel: np.ndarray,
    groups: np.ndarray,
    folds: list[tuple[np.ndarray, np.ndarray]],
    full_metrics: dict[str, float],
    use_lgbm: bool,
    seed: int = 42,
) -> list[dict[str, Any]]:
    results = []
    feat_idx = {name: i for i, name in enumerate(FEATURE_NAMES)}
    for group_name, cols in FEATURE_GROUPS.items():
        X_abl = X.copy()
        for c in cols:
            X_abl[:, feat_idx[c]] = 0.0
        oof_abl = np.zeros_like(y)
        for train_idx, val_idx in folds:
            if use_lgbm:
                art, _ = fit_lightgbm_ranker(X_abl[train_idx], rel[train_idx], groups[train_idx], seed=seed)
            else:
                art = fit_lambdarank_gbdt(X_abl[train_idx], rel[train_idx], groups[train_idx])
            oof_abl[val_idx] = predict_batch(art, X_abl[val_idx])
        m_abl = evaluate_ranking(y, rel, oof_abl, groups)
        delta_ndcg = round(m_abl["ndcg_at_10"] - full_metrics["ndcg_at_10"], 4)
        delta_mrr = round(m_abl["mrr"] - full_metrics["mrr"], 4)
        delta_auc = round(m_abl["roc_auc"] - full_metrics["roc_auc"], 4)
        results.append(
            {
                "ablated_group": group_name,
                "dropped_features": cols,
                "ndcg_at_10": m_abl["ndcg_at_10"],
                "delta_ndcg_at_10": delta_ndcg,
                "mrr": m_abl["mrr"],
                "delta_mrr": delta_mrr,
                "roc_auc": m_abl["roc_auc"],
                "delta_roc_auc": delta_auc,
            }
        )
    return results


def _compute_shap_and_figures(
    X: np.ndarray,
    lgb_model: Any | None,
    metrics_by_model: dict[str, dict[str, float]],
    ablation_rows: list[dict[str, Any]],
    feature_importances: dict[str, float],
    figures_dir: Path | None,
    dataset_label: str,
) -> dict[str, float]:
    """Computes SHAP importances and renders comparison/ablation/SHAP figures."""
    mean_abs_shap: dict[str, float] = {}
    shap_values_arr: np.ndarray | None = None
    X_sample = X

    if lgb_model is not None:
        try:
            import shap  # type: ignore

            rng = np.random.default_rng(42)
            if len(X) > 1200:
                idx = rng.choice(len(X), size=1200, replace=False)
                X_sample = X[idx]
            explainer = shap.TreeExplainer(lgb_model)
            sv = explainer.shap_values(X_sample)
            if isinstance(sv, list):
                sv = sv[-1]
            sv = np.asarray(sv, dtype=np.float64)
            if sv.ndim == 3:
                sv = sv[:, :, -1]
            shap_values_arr = sv
            mean_abs = np.mean(np.abs(sv), axis=0)
            mean_abs_shap = {
                FEATURE_NAMES[i]: round(float(mean_abs[i]), 5) for i in range(len(FEATURE_NAMES))
            }
        except Exception as exc:
            print(f"[warn] SHAP TreeExplainer fallback to gain importances: {exc}", file=sys.stderr)

    if not mean_abs_shap:
        mean_abs_shap = {k: float(v) for k, v in feature_importances.items()}

    if figures_dir is None:
        return mean_abs_shap

    try:
        import matplotlib

        matplotlib.use("Agg")
        import matplotlib.pyplot as plt

        figures_dir.mkdir(parents=True, exist_ok=True)
        plt.rcParams["axes.edgecolor"] = "#CBD5E1"
        plt.rcParams["axes.linewidth"] = 0.8

        # 1. Model Comparison Figure
        names = list(metrics_by_model.keys())
        ndcgs = [metrics_by_model[k]["ndcg_at_10"] for k in names]
        mrrs = [metrics_by_model[k]["mrr"] for k in names]

        fig, ax = plt.subplots(figsize=(10.5, 5.0), dpi=160)
        x_pos = np.arange(len(names))
        width = 0.36
        b1 = ax.bar(x_pos - width / 2, ndcgs, width, label="NDCG@10", color="#0F766E")
        b2 = ax.bar(x_pos + width / 2, mrrs, width, label="MRR", color="#2563EB")
        for bar in list(b1) + list(b2):
            h = bar.get_height()
            ax.annotate(f"{h:.4f}", (bar.get_x() + bar.get_width() / 2, h),
                        xytext=(0, 3), textcoords="offset points", ha="center", va="bottom", fontsize=8)
        ax.set_xticks(x_pos)
        ax.set_xticklabels(names, rotation=15, ha="right", fontsize=9)
        ax.set_ylim(0.0, min(1.08, max(max(ndcgs), max(mrrs)) + 0.14))
        ax.set_ylabel("Metric Value")
        ax.set_title(f"Model Comparison on {dataset_label} (5-fold GroupKFold)")
        ax.legend(frameon=False, loc="upper left")
        ax.grid(axis="y", linestyle="--", alpha=0.35)
        fig.tight_layout()
        fig.savefig(figures_dir / "model_comparison.png", dpi=160)
        plt.close(fig)

        # 2. Ablation Study Figure
        if ablation_rows:
            groups_lbl = [r["ablated_group"] for r in ablation_rows]
            deltas = [r["delta_ndcg_at_10"] for r in ablation_rows]
            order = np.argsort(deltas)  # most negative first (largest drop)
            groups_lbl = [groups_lbl[i] for i in order]
            deltas = [deltas[i] for i in order]

            fig, ax = plt.subplots(figsize=(9.5, 4.2), dpi=160)
            colors = ["#DC2626" if d < 0 else "#16A34A" for d in deltas]
            bars = ax.barh(groups_lbl, deltas, color=colors, height=0.55)
            ax.axvline(0.0, color="#334155", linewidth=1.0)
            for bar, d in zip(bars, deltas):
                offset = -6 if d < 0 else 6
                ha = "right" if d < 0 else "left"
                ax.annotate(f"{d:+.4f}", (d, bar.get_y() + bar.get_height() / 2),
                            xytext=(offset, 0), textcoords="offset points", ha=ha, va="center", fontsize=9, fontweight="bold")
            span = max(0.01, max(abs(x) for x in deltas) * 1.35)
            ax.set_xlim(-span, span)
            ax.set_xlabel("Δ NDCG@10 (relative to full model)")
            ax.set_title(f"Feature Group Ablation Study ({dataset_label})")
            ax.grid(axis="x", linestyle="--", alpha=0.35)
            fig.tight_layout()
            fig.savefig(figures_dir / "ablation_ndcg10.png", dpi=160)
            plt.close(fig)

        # 3. SHAP Summary Figure
        sorted_feats = sorted(mean_abs_shap.items(), key=lambda kv: kv[1], reverse=True)
        feat_names_sorted = [k for k, _ in sorted_feats][::-1]
        shap_vals_sorted = [v for _, v in sorted_feats][::-1]

        fig, axes = plt.subplots(1, 2 if shap_values_arr is not None else 1, figsize=(12.5, 5.2), dpi=160)
        ax_bar = axes[0] if shap_values_arr is not None else axes
        ax_bar.barh(feat_names_sorted, shap_vals_sorted, color="#0F766E", height=0.65)
        for idx_y, val in enumerate(shap_vals_sorted):
            ax_bar.annotate(f"{val:.4f}", (val, idx_y), xytext=(4, 0), textcoords="offset points", va="center", fontsize=8)
        ax_bar.set_xlim(0.0, max(1e-4, max(shap_vals_sorted) * 1.22))
        ax_bar.set_xlabel("mean(|SHAP value|)")
        ax_bar.set_title(f"Global Feature Importance ({dataset_label})")
        ax_bar.grid(axis="x", linestyle="--", alpha=0.35)

        if shap_values_arr is not None:
            ax_dot = axes[1]
            feat_idx_map = {n: i for i, n in enumerate(FEATURE_NAMES)}
            for y_idx, fname in enumerate(feat_names_sorted):
                col_i = feat_idx_map[fname]
                sv_col = shap_values_arr[:, col_i]
                fv_col = X_sample[:, col_i]
                rng_j = np.random.default_rng(col_i + 101)
                jitter = y_idx + rng_j.uniform(-0.18, 0.18, size=len(sv_col))
                sc = ax_dot.scatter(sv_col, jitter, c=fv_col, cmap="coolwarm", s=8, alpha=0.65, vmin=0.0, vmax=1.0)
            ax_dot.axvline(0.0, color="#334155", linewidth=0.9)
            ax_dot.set_yticks(range(len(feat_names_sorted)))
            ax_dot.set_yticklabels([])
            ax_dot.set_xlabel("SHAP impact on ranking logit (positive = higher priority)")
            ax_dot.set_title("SHAP Impact Direction (colored by feature value [0..1])")
            ax_dot.grid(axis="x", linestyle="--", alpha=0.35)
            fig.colorbar(sc, ax=ax_dot, fraction=0.04, pad=0.02, label="Feature Value")

        fig.tight_layout()
        fig.savefig(figures_dir / "shap_summary.png", dpi=160)
        plt.close(fig)
    except Exception as exc:
        print(f"[warn] figure rendering skipped: {exc}", file=sys.stderr)

    return mean_abs_shap


def _export_parity_vectors(model: dict[str, Any], X: np.ndarray, parity_path: Path) -> None:
    rng = np.random.default_rng(12345)
    sample = [
        [0.0] * len(FEATURE_NAMES),
        [1.0] * len(FEATURE_NAMES),
        [0.5] * len(FEATURE_NAMES),
    ]
    if len(X) > 0:
        pick = rng.choice(len(X), size=min(47, len(X)), replace=False)
        for idx in pick:
            sample.append([float(v) for v in X[idx]])

    vectors = []
    for vec in sample:
        py_score = float(predict_artifact(model, vec))
        vectors.append({"features": vec, "expected_score": py_score})

    parity_path.parent.mkdir(parents=True, exist_ok=True)
    parity_path.write_text(
        json.dumps(
            {
                "algorithm_version": model["algorithm_version"],
                "model_type": model["model_type"],
                "tolerance": 1e-9,
                "vectors": vectors,
            },
            indent=2,
            allow_nan=False,
        ),
        encoding="utf-8",
    )


def _evaluate_suite(
    X: np.ndarray,
    y: np.ndarray,
    rel: np.ndarray,
    groups: np.ndarray,
    seed: int = 42,
) -> dict[str, Any]:
    folds = group_kfold_indices(groups, n_splits=5)
    oof_baseline = np.array([baseline_score(row) for row in X], dtype=np.float64)
    oof_logreg = np.zeros_like(y)
    oof_gbdt = np.zeros_like(y)
    oof_lambda = np.zeros_like(y)
    oof_lgbm = np.zeros_like(y)
    oof_catboost = np.zeros_like(y)

    has_lgbm = True
    has_catboost = True

    for train_idx, val_idx in folds:
        lr_model = fit_logreg(X[train_idx], y[train_idx])
        oof_logreg[val_idx] = predict_batch(lr_model, X[val_idx])

        gb_model = fit_gbdt(X[train_idx], y[train_idx])
        oof_gbdt[val_idx] = predict_batch(gb_model, X[val_idx])

        lrk_model = fit_lambdarank_gbdt(X[train_idx], rel[train_idx], groups[train_idx])
        oof_lambda[val_idx] = predict_batch(lrk_model, X[val_idx])

        if has_lgbm:
            try:
                lgb_art, _ = fit_lightgbm_ranker(X[train_idx], rel[train_idx], groups[train_idx], seed=seed)
                oof_lgbm[val_idx] = predict_batch(lgb_art, X[val_idx])
            except ImportError:
                has_lgbm = False

        if has_catboost:
            try:
                cb_model = fit_catboost_ranker(X[train_idx], y[train_idx], rel[train_idx], groups[train_idx], seed=seed)
                raw_cb = cb_model.predict(X[val_idx])
                oof_catboost[val_idx] = 1.0 / (1.0 + np.exp(-np.clip(raw_cb, -35.0, 35.0)))
            except ImportError:
                has_catboost = False

    metrics: dict[str, dict[str, float]] = {
        "Deterministic Baseline": evaluate_ranking(y, rel, oof_baseline, groups),
        "L2 Logistic Regression": evaluate_ranking(y, rel, oof_logreg, groups),
        "NumPy GBDT (Logloss)": evaluate_ranking(y, rel, oof_gbdt, groups),
        "NumPy LambdaRank GBDT": evaluate_ranking(y, rel, oof_lambda, groups),
    }
    oof_scores: dict[str, np.ndarray] = {
        "Deterministic Baseline": oof_baseline,
        "L2 Logistic Regression": oof_logreg,
        "NumPy GBDT (Logloss)": oof_gbdt,
        "NumPy LambdaRank GBDT": oof_lambda,
    }

    if has_lgbm:
        metrics["LightGBM (LambdaRank)"] = evaluate_ranking(y, rel, oof_lgbm, groups)
        oof_scores["LightGBM (LambdaRank)"] = oof_lgbm
    if has_catboost:
        metrics["CatBoost (YetiRank)"] = evaluate_ranking(y, rel, oof_catboost, groups)
        oof_scores["CatBoost (YetiRank)"] = oof_catboost

    # Select best portable JSON-tree model (LightGBM LambdaRank or NumPy LambdaRank/GBDT)
    portable_candidates = [
        ("LightGBM (LambdaRank)", "lgbm"),
        ("NumPy LambdaRank GBDT", "numpy_lambdarank"),
        ("NumPy GBDT (Logloss)", "numpy_gbdt"),
    ]
    best_name, best_key = max(
        ((n, k) for n, k in portable_candidates if n in metrics),
        key=lambda item: (metrics[item[0]]["ndcg_at_10"], metrics[item[0]]["mrr"]),
    )

    lgb_full = None
    if best_key == "lgbm":
        final_model, lgb_full = fit_lightgbm_ranker(X, rel, groups, seed=seed)
    elif best_key == "numpy_lambdarank":
        final_model = fit_lambdarank_gbdt(X, rel, groups)
    else:
        final_model = fit_gbdt(X, y)

    gain, ci_low, ci_high = bootstrap_ndcg_diff(
        rel, oof_scores[best_name], oof_baseline, groups, seed=seed
    )

    return {
        "folds": folds,
        "metrics": metrics,
        "oof_scores": oof_scores,
        "best_model_name": best_name,
        "best_key": best_key,
        "final_model": final_model,
        "lgb_full": lgb_full,
        "gain_vs_baseline_ndcg10": gain,
        "gain_ci95": [ci_low, ci_high],
        "has_lgbm": has_lgbm,
        "has_catboost": has_catboost,
    }


def _render_markdown_table(metrics: dict[str, dict[str, float]], highlight: str) -> str:
    lines = [
        "| Модель | NDCG@10 | Precision@5 | MRR | HitRate@10 | ROC-AUC | Brier Score (ниже = лучше) |",
        "|---|---:|---:|---:|---:|---:|---:|",
    ]
    for name, m in metrics.items():
        label = f"**{name} (production)**" if name == highlight else name
        lines.append(
            f"| {label} | {m['ndcg_at_10']:.4f} | {m['precision_at_5']:.4f} | "
            f"{m['mrr']:.4f} | {m['hit_rate_at_10']:.4f} | {m['roc_auc']:.4f} | {m['brier_score']:.4f} |"
        )
    return "\n".join(lines)


def run_experiment(
    artifact_path: Path = DEFAULT_ARTIFACT_PATH,
    report_path: Path = DEFAULT_REPORT_PATH,
    input_path: Path | None = None,
    parity_path: Path | None = None,
    figures_dir: Path | None = None,
    n_users: int = 160,
    candidates_per_user: int = 30,
    seed: int = 42,
    skip_synthetic_sanity: bool = False,
) -> dict[str, Any]:
    now_iso = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    real_meta: dict[str, Any] | None = None

    if input_path is not None and input_path.is_file():
        X, y, rel, groups, real_meta = load_real_interactions(input_path)
        dataset_label = f"Real PostgreSQL ({real_meta['n_users']} users, {real_meta['n_rows']} events)"
    else:
        X, y, rel, groups = generate_benchmark_dataset(
            n_users=n_users, candidates_per_user=candidates_per_user, seed=seed
        )
        dataset_label = f"Synthetic Pre-Train Benchmark ({n_users} users, {len(y)} pairs)"

    suite = _evaluate_suite(X, y, rel, groups, seed=seed)
    final_model: dict[str, Any] = suite["final_model"]
    best_name: str = suite["best_model_name"]
    metrics_primary = suite["metrics"]

    ablation_rows = _compute_ablation_study(
        X, y, rel, groups, suite["folds"], metrics_primary[best_name],
        use_lgbm=suite["best_key"] == "lgbm", seed=seed,
    )

    resolved_figures_dir = figures_dir
    if resolved_figures_dir is None and artifact_path.resolve() == DEFAULT_ARTIFACT_PATH.resolve():
        resolved_figures_dir = DEFAULT_FIGURES_DIR

    shap_map = _compute_shap_and_figures(
        X,
        suite["lgb_full"],
        metrics_primary,
        ablation_rows,
        final_model["feature_importances"],
        resolved_figures_dir,
        dataset_label,
    )

    # Full-dataset predictions & drift reference quantiles
    full_scores = predict_batch(final_model, X)
    sample_diff = max(
        abs(predict_artifact(final_model, X[i]) - float(full_scores[i]))
        for i in range(min(50, len(X)))
    )
    if sample_diff >= 1e-9:
        raise RuntimeError(f"artifact evaluator mismatch: {sample_diff}")

    final_model["trained_at"] = now_iso
    final_model["dataset"] = real_meta or {
        "kind": "synthetic_pretrain_benchmark_v1",
        "n_users": n_users,
        "candidates_per_user": candidates_per_user,
        "n_rows": int(len(y)),
        "positive_rate": round(float(y.mean()), 4),
        "cv_scheme": "5-fold GroupKFold(user_id)",
        "seed": seed,
    }
    final_model["offline_metrics"] = {
        "baseline": metrics_primary["Deterministic Baseline"],
        "logreg": metrics_primary["L2 Logistic Regression"],
        "gbdt": metrics_primary[best_name],
        "all_models": metrics_primary,
        "best_model": best_name,
        "best_vs_baseline_ndcg10_gain": suite["gain_vs_baseline_ndcg10"],
        "best_vs_baseline_ndcg10_ci95": suite["gain_ci95"],
        # Keep legacy key names for downstream unit test compatibility
        "gbdt_vs_baseline_ndcg10_gain": suite["gain_vs_baseline_ndcg10"],
        "gbdt_vs_baseline_ndcg10_ci95": suite["gain_ci95"],
    }
    final_model["ablation_study"] = ablation_rows
    final_model["shap_importance"] = shap_map
    final_model["drift_reference"] = _compute_drift_reference(X, full_scores)

    # Optional secondary synthetic sanity suite when primary is real PostgreSQL data
    syn_suite = None
    if real_meta is not None and not skip_synthetic_sanity:
        Xs, ys, rels, gs = generate_benchmark_dataset(n_users=n_users, candidates_per_user=candidates_per_user, seed=seed)
        syn_suite = _evaluate_suite(Xs, ys, rels, gs, seed=seed)
        final_model["synthetic_sanity_metrics"] = {
            "all_models": syn_suite["metrics"],
            "best_model": syn_suite["best_model_name"],
            "gain_vs_baseline_ndcg10": syn_suite["gain_vs_baseline_ndcg10"],
            "gain_ci95": syn_suite["gain_ci95"],
        }

    artifact_path.parent.mkdir(parents=True, exist_ok=True)
    artifact_path.write_text(json.dumps(final_model, indent=2, allow_nan=False), encoding="utf-8")

    if parity_path is not None:
        _export_parity_vectors(final_model, X, parity_path)

    # Build rich benchmark report
    ablation_lines = "\n".join(
        f"| Без `{r['ablated_group']}` ({', '.join(r['dropped_features'])}) | {r['ndcg_at_10']:.4f} | "
        f"{r['delta_ndcg_at_10']:+.4f} | {r['delta_mrr']:+.4f} | {r['delta_roc_auc']:+.4f} |"
        for r in ablation_rows
    )
    shap_sorted = sorted(shap_map.items(), key=lambda kv: kv[1], reverse=True)
    shap_lines = "\n".join(
        f"| `{k}` | {v:.5f} | {final_model['feature_importances'].get(k, 0.0):.4f} |"
        for k, v in shap_sorted
    )

    sections = [
        f"# Экспериментальная оценка ML-рекомендателя DET Academy\n",
        f"**Дата обучения:** {now_iso}  ",
        f"**Продакшен-модель:** `{final_model['algorithm_version']}` (`{best_name}`, `{final_model['model_type']}`)  ",
        f"**Схема валидации:** 5-fold `GroupKFold` строго по `user_id` (исключена утечка пользователей между фолдами).  ",
        f"**Основной датасет:** {dataset_label}, доля положительного отклика: {float(y.mean()):.2%}.\n",
        "---\n",
        "## 1. Сравнение 6 моделей на основном датасете (Out-of-Fold)\n",
        _render_markdown_table(metrics_primary, best_name),
        f"\n**Прирост `{best_name}` относительно Baseline по NDCG@10:** "
        f"`{suite['gain_vs_baseline_ndcg10']:+.4f}` "
        f"(95% bootstrap ДИ по пользователям: `[{suite['gain_ci95'][0]:+.4f}, {suite['gain_ci95'][1]:+.4f}]`).\n",
        "---\n",
        "## 2. Ablation Study (вклад групп признаков в NDCG@10)\n",
        "| Отключённый блок признаков | NDCG@10 | Δ NDCG@10 | Δ MRR | Δ ROC-AUC |\n|---|---:|---:|---:|---:|\n" + ablation_lines + "\n",
        "---\n",
        "## 3. Интерпретация признаков: SHAP и Gain Share\n",
        "| Признак | mean(\\|SHAP\\|) | Gain Share |\n|---|---:|---:|\n" + shap_lines + "\n",
    ]
    if syn_suite is not None:
        sections.extend([
            "---\n",
            "## 4. Synthetic Pre-Train / Sanity Benchmark (ZPD + SRS, 160 users × 30 candidates = 4800 pairs)\n",
            "> Синтетический бенчмарк используется исключительно как sanity check нелинейного ранжирования и cold-start fallback; основным доказательством качества служат реальные хронологические логи PostgreSQL в разделе 1.\n",
            _render_markdown_table(syn_suite["metrics"], syn_suite["best_model_name"]),
            f"\n**Прирост на синтетике (`{syn_suite['best_model_name']}` vs Baseline):** `{syn_suite['gain_vs_baseline_ndcg10']:+.4f}` (`[{syn_suite['gain_ci95'][0]:+.4f}, {syn_suite['gain_ci95'][1]:+.4f}]`).\n",
        ])

    sections.extend([
        "---\n",
        "## 5. Графики и воспроизведение\n",
        "- Сравнение моделей: `docs/figures/model_comparison.png`\n",
        "- Ablation Study: `docs/figures/ablation_ndcg10.png`\n",
        "- SHAP Summary: `docs/figures/shap_summary.png`\n\n",
        "```bash\n",
        "python ml/export_postgres_dataset.py --mode interactions --output ml/data/real_interactions.json\n",
        "python ml/train_and_eval.py --input ml/data/real_interactions.json\n",
        "python -m pytest ml/ -v\n",
        "```\n",
    ])

    report_path.parent.mkdir(parents=True, exist_ok=True)
    report_path.write_text("\n".join(sections), encoding="utf-8")

    # Record structured run telemetry (safe in isolated unit tests when tracking to temp or repo)
    if artifact_path.resolve() == DEFAULT_ARTIFACT_PATH.resolve():
        log_experiment_run(
            dataset_kind=final_model["dataset"]["kind"],
            model_name=best_name,
            algorithm_version=final_model["algorithm_version"],
            params={"n_rows": len(y), "n_users": int(len(np.unique(groups))), "cv": "5-fold GroupKFold"},
            metrics=metrics_primary[best_name],
            extra={"baseline_ndcg10": metrics_primary["Deterministic Baseline"]["ndcg_at_10"]},
            artifact_paths=[artifact_path, report_path],
        )

    return final_model


def main() -> None:
    parser = argparse.ArgumentParser(description="Train & evaluate DET Academy ML recommender")
    parser.add_argument("--input", type=Path, default=None, help="Path to real_interactions.json exported from PostgreSQL")
    parser.add_argument("--synthetic", action="store_true", help="Force synthetic benchmark dataset")
    parser.add_argument("--users", type=int, default=160)
    parser.add_argument("--candidates", type=int, default=30)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--artifact", type=Path, default=DEFAULT_ARTIFACT_PATH)
    parser.add_argument("--parity-out", type=Path, default=DEFAULT_PARITY_PATH)
    parser.add_argument("--report", type=Path, default=DEFAULT_REPORT_PATH)
    parser.add_argument("--figures-dir", type=Path, default=DEFAULT_FIGURES_DIR)
    parser.add_argument("--no-save", action="store_true", help="Write outputs to a temporary directory instead of overwriting committed artifacts")
    parser.add_argument("--min-ndcg10", type=float, default=0.0, help="Fail if selected model NDCG@10 < threshold")
    args = parser.parse_args()

    chosen_input = None if args.synthetic else args.input
    if chosen_input is None and not args.synthetic:
        candidate_real = REPO_ROOT / "ml" / "data" / "real_interactions.json"
        if candidate_real.is_file():
            chosen_input = candidate_real

    if args.no_save:
        with tempfile.TemporaryDirectory() as tmpdir:
            tmp = Path(tmpdir)
            model = run_experiment(
                artifact_path=tmp / "model.json",
                report_path=tmp / "report.md",
                input_path=chosen_input,
                parity_path=tmp / "parity.json",
                figures_dir=tmp / "figures",
                n_users=args.users,
                candidates_per_user=args.candidates,
                seed=args.seed,
            )
    else:
        model = run_experiment(
            artifact_path=args.artifact,
            report_path=args.report,
            input_path=chosen_input,
            parity_path=args.parity_out,
            figures_dir=args.figures_dir,
            n_users=args.users,
            candidates_per_user=args.candidates,
            seed=args.seed,
        )
    print(json.dumps(model["offline_metrics"], indent=2))
    best_ndcg = float(model["offline_metrics"]["gbdt"]["ndcg_at_10"])
    if best_ndcg < args.min_ndcg10:
        print(f"QUALITY GATE FAILED: NDCG@10 {best_ndcg:.4f} < {args.min_ndcg10:.4f}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
