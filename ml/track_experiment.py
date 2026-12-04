"""Lightweight experiment tracking for DET Academy ML recommender runs.

Records every training/evaluation run into a compact, Git-tracked JSONL ledger
(`ml/experiments/runs.jsonl`) and optionally logs parameters/metrics/artifacts to
MLflow when `mlflow` is installed and `MLFLOW_DISABLED` is not set.
"""

from __future__ import annotations

import json
import os
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Mapping

REPO_ROOT = Path(__file__).resolve().parents[1]
DEFAULT_RUNS_LOG = REPO_ROOT / "ml" / "experiments" / "runs.jsonl"


def log_experiment_run(
    *,
    dataset_kind: str,
    model_name: str,
    algorithm_version: str,
    params: Mapping[str, Any],
    metrics: Mapping[str, float],
    extra: Mapping[str, Any] | None = None,
    runs_log: Path = DEFAULT_RUNS_LOG,
    artifact_paths: list[Path] | None = None,
) -> dict[str, Any]:
    record = {
        "timestamp_utc": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "dataset_kind": dataset_kind,
        "model_name": model_name,
        "algorithm_version": algorithm_version,
        "params": dict(params),
        "metrics": {k: round(float(v), 6) for k, v in metrics.items()},
        "extra": dict(extra or {}),
    }

    runs_log.parent.mkdir(parents=True, exist_ok=True)
    with runs_log.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(record, ensure_ascii=False, allow_nan=False) + "\n")

    if os.environ.get("MLFLOW_DISABLED", "").strip().lower() not in ("1", "true", "yes"):
        try:
            import mlflow  # type: ignore

            tracking_uri = os.environ.get(
                "MLFLOW_TRACKING_URI",
                (REPO_ROOT / "mlruns").resolve().as_uri(),
            )
            mlflow.set_tracking_uri(tracking_uri)
            mlflow.set_experiment("det-academy-recommender")
            with mlflow.start_run(run_name=f"{dataset_kind}-{algorithm_version}"):
                mlflow.log_params({k: str(v)[:250] for k, v in params.items()})
                mlflow.log_metrics(record["metrics"])
                for p in artifact_paths or []:
                    if p.is_file():
                        mlflow.log_artifact(str(p))
        except Exception:
            # Never fail offline/CI training if MLflow backend is absent or read-only.
            pass

    return record
