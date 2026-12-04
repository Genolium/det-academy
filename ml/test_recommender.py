"""Unit tests for the ML exercise recommender pipeline."""

from __future__ import annotations

import json
import tempfile
import unittest
from pathlib import Path

import numpy as np

from features import FEATURE_NAMES, baseline_score, predict_artifact
from train_and_eval import (
    generate_benchmark_dataset,
    group_kfold_indices,
    predict_batch,
    roc_auc,
    run_experiment,
)


class RecommenderPipelineTest(unittest.TestCase):
    def test_group_kfold_has_zero_user_leakage(self) -> None:
        _, _, _, groups = generate_benchmark_dataset(n_users=40, candidates_per_user=15, seed=7)
        for train_idx, val_idx in group_kfold_indices(groups, n_splits=5):
            train_users = set(groups[train_idx].tolist())
            val_users = set(groups[val_idx].tolist())
            self.assertEqual(len(train_users & val_users), 0)

    def test_gbdt_beats_baseline_and_exports_valid_artifact(self) -> None:
        with tempfile.TemporaryDirectory() as tmpdir:
            artifact_path = Path(tmpdir) / "model_v1.json"
            report_path = Path(tmpdir) / "benchmark.md"
            model = run_experiment(
                artifact_path=artifact_path,
                report_path=report_path,
                n_users=100,
                candidates_per_user=25,
                seed=42,
            )
            self.assertTrue(artifact_path.is_file())
            self.assertTrue(report_path.is_file())

            loaded = json.loads(artifact_path.read_text(encoding="utf-8"))
            self.assertIn(loaded["model_type"], ("gbdt_binary", "gbdt_ranker"))
            self.assertEqual(tuple(loaded["feature_names"]), FEATURE_NAMES)
            self.assertGreater(len(loaded["trees"]), 10)

            metrics = model["offline_metrics"]
            self.assertGreater(metrics["gbdt"]["ndcg_at_10"], metrics["baseline"]["ndcg_at_10"])
            self.assertGreater(metrics["gbdt"]["roc_auc"], metrics["baseline"]["roc_auc"])
            self.assertGreater(metrics["gbdt_vs_baseline_ndcg10_ci95"][0], 0.0)

            # Verify scalar evaluator matches batch evaluator on random points
            X, _, _, _ = generate_benchmark_dataset(n_users=5, candidates_per_user=10, seed=99)
            batch_scores = predict_batch(loaded, X)
            for i in range(len(X)):
                scalar = predict_artifact(loaded, X[i].tolist())
                self.assertAlmostEqual(scalar, float(batch_scores[i]), places=7)
                self.assertGreaterEqual(scalar, 0.0)
                self.assertLessEqual(scalar, 1.0)

    def test_baseline_score_is_bounded_and_monotonic_for_due_error(self) -> None:
        base = [0.2, 0.0, 0.5, 0.2, 0.0, 0.8, 0.3, 0.1, 0.9, 0.5, 0.6, 0.2]
        due = list(base)
        due[4] = 1.0
        s_base = baseline_score(base)
        s_due = baseline_score(due)
        self.assertGreater(s_due, s_base)
        self.assertGreaterEqual(s_base, 0.0)
        self.assertLessEqual(s_due, 1.0)

    def test_non_finite_and_invalid_length_features_are_rejected(self) -> None:
        valid = [0.2] * len(FEATURE_NAMES)
        with self.assertRaises(ValueError):
            baseline_score(valid[:-1])
        nan_vec = list(valid)
        nan_vec[0] = float("nan")
        with self.assertRaises(ValueError):
            baseline_score(nan_vec)
        inf_vec = list(valid)
        inf_vec[2] = float("inf")
        with self.assertRaises(ValueError):
            predict_artifact({"model_type": "gbdt_binary", "base_score": 0.0, "trees": []}, inf_vec)

    def test_committed_artifact_matches_parity_vectors(self) -> None:
        repo_root = Path(__file__).resolve().parent.parent
        artifact_path = repo_root / "backend" / "internal" / "service" / "recommender" / "artifacts" / "model_v1.json"
        parity_path = repo_root / "backend" / "internal" / "service" / "recommender" / "artifacts" / "parity_vectors.json"
        artifact = json.loads(artifact_path.read_text(encoding="utf-8"))
        parity = json.loads(parity_path.read_text(encoding="utf-8"))
        self.assertEqual(artifact["algorithm_version"], parity["algorithm_version"])
        self.assertGreaterEqual(len(parity["vectors"]), 5)
        for vec in parity["vectors"]:
            got = predict_artifact(artifact, vec["features"])
            self.assertLess(abs(got - vec["expected_score"]), 1e-9)

    def test_roc_auc_handles_ties_fairly(self) -> None:
        y_true = np.array([1.0, 0.0, 1.0, 0.0])
        tied_scores = np.array([0.5, 0.5, 0.5, 0.5])
        self.assertAlmostEqual(roc_auc(y_true, tied_scores), 0.5, places=7)
        with self.assertRaises(ValueError):
            roc_auc(y_true, np.array([0.5, float("nan"), 0.5, 0.5]))


if __name__ == "__main__":
    unittest.main()
