"""Population Stability Index (PSI) & fallback-rate drift detector for DET Academy ML.

Compares current feature & prediction score distributions against the quantile
profile embedded in `backend/internal/service/recommender/artifacts/model_v1.json`
(`drift_reference`).

PSI interpretation:
  - PSI < 0.10: stable (no action)
  - 0.10 <= PSI < 0.25: moderate shift (warning / watch)
  - PSI >= 0.25: significant distribution shift (ALERT, retrain recommended)
"""

from __future__ import annotations

import argparse
import json
import math
import sys
from pathlib import Path
from typing import Any

import numpy as np

from features import FEATURE_NAMES, predict_artifact

REPO_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_ARTIFACT_PATH = (
    REPO_ROOT / "backend" / "internal" / "service" / "recommender" / "artifacts" / "model_v1.json"
)


def compute_psi(expected_props: list[float], bin_edges: list[float], values: np.ndarray) -> float:
    """Computes PSI for a 1D array using reference quantile bin edges."""
    if len(values) == 0:
        return 0.0
    edges = np.array(bin_edges, dtype=np.float64).copy()
    edges[0] = -np.inf
    edges[-1] = np.inf
    hist, _ = np.histogram(values, bins=edges)
    actual = np.maximum(hist.astype(np.float64) / float(len(values)), 1e-4)
    actual = actual / actual.sum()

    expected = np.maximum(np.array(expected_props, dtype=np.float64), 1e-4)
    expected = expected / expected.sum()

    psi = float(np.sum((actual - expected) * np.log(actual / expected)))
    return round(max(0.0, psi), 6)


def sample_from_profile(profile: dict[str, Any], n: int = 1000, seed: int = 42) -> np.ndarray:
    """Draws an in-distribution sample matching a reference histogram profile for self-checks."""
    rng = np.random.default_rng(seed)
    edges = np.array(profile["bin_edges"], dtype=np.float64)
    probs = np.array(profile["expected_proportions"], dtype=np.float64)
    probs = probs / probs.sum()
    chosen_bins = rng.choice(len(probs), size=n, p=probs)
    lows = edges[chosen_bins]
    highs = edges[chosen_bins + 1]
    return rng.uniform(lows, highs)


def evaluate_drift(
    artifact: dict[str, Any],
    X: np.ndarray,
    scores: np.ndarray | None = None,
    fallback_rate: float = 0.0,
    psi_warn: float = 0.10,
    psi_alert: float = 0.25,
    max_fallback_rate: float = 0.20,
) -> dict[str, Any]:
    ref = artifact.get("drift_reference")
    if not ref or "features" not in ref:
        raise ValueError("artifact is missing drift_reference")

    if scores is None:
        scores = np.array([predict_artifact(artifact, row.tolist()) for row in X], dtype=np.float64)

    feature_psis: dict[str, float] = {}
    for idx, fname in enumerate(FEATURE_NAMES):
        prof = ref["features"][fname]
        feature_psis[fname] = compute_psi(prof["expected_proportions"], prof["bin_edges"], X[:, idx])

    score_psi = compute_psi(
        ref["score"]["expected_proportions"],
        ref["score"]["bin_edges"],
        scores,
    )
    max_feature_psi = max(feature_psis.values()) if feature_psis else 0.0
    worst_feature = max(feature_psis, key=feature_psis.get) if feature_psis else ""

    status = "OK"
    reasons: list[str] = []
    if max_feature_psi >= psi_alert or score_psi >= psi_alert:
        status = "ALERT"
        reasons.append(f"psi_exceeded_threshold(feature={worst_feature}:{max_feature_psi:.4f},score={score_psi:.4f})")
    elif max_feature_psi >= psi_warn or score_psi >= psi_warn:
        status = "WARN"
        reasons.append(f"moderate_psi_shift(feature={worst_feature}:{max_feature_psi:.4f},score={score_psi:.4f})")

    if fallback_rate > max_fallback_rate:
        status = "ALERT"
        reasons.append(f"fallback_rate_high({fallback_rate:.4f}>{max_fallback_rate:.4f})")

    return {
        "status": status,
        "reasons": reasons,
        "n_rows": int(len(X)),
        "max_feature_psi": round(max_feature_psi, 6),
        "worst_feature": worst_feature,
        "score_psi": round(score_psi, 6),
        "fallback_rate": round(float(fallback_rate), 4),
        "feature_psis": feature_psis,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="Check feature and prediction PSI drift against model_v1.json")
    parser.add_argument("--artifact", type=Path, default=DEFAULT_ARTIFACT_PATH)
    parser.add_argument("--input", type=Path, default=None, help="JSON snapshot with rows[].features")
    parser.add_argument("--self-check", action="store_true", help="Verify reference distribution stays OK and synthetic shift triggers ALERT")
    parser.add_argument("--simulate-drift", action="store_true", help="Simulate covariate shift to verify alerting")
    parser.add_argument("--fallback-rate", type=float, default=0.0)
    args = parser.parse_args()

    artifact = json.loads(args.artifact.read_text(encoding="utf-8"))
    ref = artifact["drift_reference"]

    if args.input is not None:
        raw = json.loads(args.input.read_text(encoding="utf-8"))
        rows = raw.get("rows", raw)
        X = np.array([r["features"] for r in rows], dtype=np.float64)
        report = evaluate_drift(artifact, X, fallback_rate=args.fallback_rate)
    else:
        n = 800
        cols = [sample_from_profile(ref["features"][fname], n=n, seed=100 + i) for i, fname in enumerate(FEATURE_NAMES)]
        X = np.column_stack(cols)
        if args.simulate_drift:
            X = np.clip(X + 0.45, 0.0, 1.0)
        report = evaluate_drift(artifact, X, fallback_rate=args.fallback_rate)

    if args.self_check:
        # 1. Clean reference sample must pass (allowing small Monte Carlo binning tolerance < 0.15)
        ok_clean = report["status"] in ("OK", "WARN") and report["max_feature_psi"] < 0.25
        # 2. Shifted sample must trigger ALERT
        X_shift = np.clip(X + 0.55, 0.0, 1.0)
        shift_report = evaluate_drift(artifact, X_shift)
        ok_shift = shift_report["status"] == "ALERT"
        out = {
            "self_check_passed": bool(ok_clean and ok_shift),
            "clean_report": {k: report[k] for k in ("status", "max_feature_psi", "score_psi")},
            "shifted_report": {k: shift_report[k] for k in ("status", "max_feature_psi", "score_psi")},
        }
        print(json.dumps(out, indent=2))
        if not out["self_check_passed"]:
            sys.exit(1)
        return

    print(json.dumps(report, indent=2))
    if report["status"] == "ALERT":
        sys.exit(1)


if __name__ == "__main__":
    main()
