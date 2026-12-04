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


def _validate_features(features: Sequence[float]) -> list[float]:
    if len(features) != len(FEATURE_NAMES):
        raise ValueError(f"expected {len(FEATURE_NAMES)} features, got {len(features)}")
    cleaned: list[float] = []
    for idx, val in enumerate(features):
        num = float(val)
        if not math.isfinite(num):
            raise ValueError(f"feature[{idx}] ({FEATURE_NAMES[idx]}) must be finite")
        cleaned.append(num)
    return cleaned


def baseline_score(features: Sequence[float]) -> float:
    """Deterministic rule-based ranking score matching Go BaselineRanker."""
    vec = _validate_features(features)
    skill_gap = vec[0]
    not_measured = vec[1]
    mastery = vec[2]
    type_err = vec[3]
    due_err = vec[4]
    diff_match = vec[5]
    days_since = vec[6]
    fail_streak = vec[7]
    budget_fit = vec[8]
    irt_info = vec[10]
    share_7d = vec[11]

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
    if not math.isfinite(raw):
        raise ValueError("baseline score produced non-finite value")
    return max(0.0, min(1.0, raw))


def sigmoid(x: float) -> float:
    if not math.isfinite(x):
        raise ValueError("sigmoid input must be finite")
    if x >= 35.0:
        return 1.0
    if x <= -35.0:
        return 0.0
    return 1.0 / (1.0 + math.exp(-x))


def eval_tree(node: Mapping[str, Any], features: Sequence[float]) -> float:
    cur = node
    depth = 0
    while "leaf" not in cur:
        depth += 1
        if depth > 64:
            raise ValueError("decision tree exceeds maximum safe depth")
        feat_idx = int(cur["feature"])
        if feat_idx < 0 or feat_idx >= len(features):
            raise ValueError(f"tree feature index out of bounds: {feat_idx}")
        if features[feat_idx] <= float(cur["threshold"]):
            cur = cur["left"]
        else:
            cur = cur["right"]
    leaf = float(cur["leaf"])
    if not math.isfinite(leaf):
        raise ValueError("tree leaf value must be finite")
    return leaf


def predict_artifact(artifact: Mapping[str, Any], features: Sequence[float]) -> float:
    """Evaluates an exported JSON model artifact (gbdt_binary, gbdt_ranker, or logreg_binary)."""
    vec = _validate_features(features)
    model_type = artifact.get("model_type")
    if model_type in ("gbdt_binary", "gbdt_ranker"):
        margin = float(artifact.get("base_score", 0.0))
        lr = float(artifact.get("learning_rate", 0.1))
        for tree in artifact.get("trees", []):
            margin += lr * eval_tree(tree, vec)
        return max(0.0, min(1.0, sigmoid(margin)))

    if model_type == "logreg_binary":
        means = artifact.get("scaler_mean") or [0.0] * len(vec)
        stds = artifact.get("scaler_std") or [1.0] * len(vec)
        weights = artifact["weights"]
        if len(means) != len(vec) or len(stds) != len(vec) or len(weights) != len(vec):
            raise ValueError("logreg artifact parameter dimensions do not match feature vector")
        bias = float(artifact["bias"])
        z = bias
        for i, val in enumerate(vec):
            std = float(stds[i]) or 1.0
            z += float(weights[i]) * ((val - float(means[i])) / std)
        return max(0.0, min(1.0, sigmoid(z)))

    raise ValueError(f"unsupported model_type: {model_type}")
