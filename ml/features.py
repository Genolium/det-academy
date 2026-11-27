"""Shared feature schema, deterministic baseline, and GBDT evaluator for DET Academy recommender.

Kept strictly aligned with backend/internal/service/recommender/features.go and embedded_ml.go
so Python offline evaluation, FastAPI inference, and Go in-process inference agree within 1e-6.
"""

from __future__ import annotations

import math
from typing import Any, Mapping, Sequence

FEATURE_NAMES: tuple[str, ...] = (
    "skill_gap_norm",
    "skill_not_measured",
    "user_skill_mastery",
    "type_error_rate",
    "due_error_match",
    "difficulty_match",
    "days_since_seen_norm",
    "recent_fail_streak",
    "time_budget_fit",
    "exam_urgency",
    "irt_fisher_info",
    "skill_share_7d",
)

FEATURE_INDEX: dict[str, int] = {name: idx for idx, name in enumerate(FEATURE_NAMES)}


def baseline_score(features: Sequence[float]) -> float:
    """Deterministic rule-based ranking score matching Go BaselineRanker."""
    skill_gap = features[0]
    not_measured = features[1]
    mastery = features[2]
    type_err = features[3]
    due_err = features[4]
    diff_match = features[5]
    days_since = features[6]
    fail_streak = features[7]
    budget_fit = features[8]
    irt_info = features[10]
    share_7d = features[11]

    raw = (
        0.28 * due_err
        + 0.24 * skill_gap
        + 0.14 * not_measured
        + 0.12 * (1.0 - mastery)
        + 0.10 * type_err
        + 0.08 * diff_match
        + 0.06 * days_since
        + 0.05 * fail_streak
        + 0.04 * budget_fit
        + 0.04 * irt_info
        - 0.10 * share_7d
    )
    return max(0.0, min(1.0, raw))


def sigmoid(x: float) -> float:
    if x >= 0:
        z = math.exp(-min(x, 60.0))
        return 1.0 / (1.0 + z)
    z = math.exp(max(x, -60.0))
    return z / (1.0 + z)


def eval_tree(node: Mapping[str, Any], features: Sequence[float]) -> float:
    cur = node
    while "leaf" not in cur:
        if features[int(cur["feature"])] <= float(cur["threshold"]):
            cur = cur["left"]
        else:
            cur = cur["right"]
    return float(cur["leaf"])


def predict_artifact(artifact: Mapping[str, Any], features: Sequence[float]) -> float:
    """Evaluates an exported JSON model artifact (gbdt_binary or logreg_binary)."""
    model_type = artifact.get("model_type")
    if model_type == "gbdt_binary":
        margin = float(artifact.get("base_score", 0.0))
        lr = float(artifact.get("learning_rate", 0.1))
        for tree in artifact.get("trees", []):
            margin += lr * eval_tree(tree, features)
        return sigmoid(margin)

    if model_type == "logreg_binary":
        means = artifact["scaler_mean"]
        stds = artifact["scaler_std"]
        weights = artifact["weights"]
        bias = float(artifact["bias"])
        z = bias
        for i, val in enumerate(features):
            std = float(stds[i]) or 1.0
            z += float(weights[i]) * ((float(val) - float(means[i])) / std)
        return sigmoid(z)

    raise ValueError(f"unsupported model_type: {model_type}")
