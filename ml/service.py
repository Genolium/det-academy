"""Optional FastAPI ML ranking microservice (activated via docker compose --profile ml).

Serves the same versioned model_v1.json artifact over HTTP so the Go backend can
either run in-process (default, 0 extra RAM) or delegate to this microservice via
RECOMMENDER_HTTP_URL with automatic fallback.
"""

from __future__ import annotations

import json
import os
from pathlib import Path
from typing import List

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from features import FEATURE_NAMES, predict_artifact

DEFAULT_MODEL_PATH = (
    Path(__file__).resolve().parents[1]
    / "backend"
    / "internal"
    / "service"
    / "recommender"
    / "artifacts"
    / "model_v1.json"
)
MODEL_PATH = Path(os.environ.get("RECOMMENDER_MODEL_PATH", str(DEFAULT_MODEL_PATH)))

app = FastAPI(title="DET Academy ML Recommender", version="1.0.0")
_ARTIFACT: dict | None = None


def load_artifact() -> dict:
    global _ARTIFACT
    if _ARTIFACT is None:
        if not MODEL_PATH.is_file():
            raise RuntimeError(f"model artifact not found: {MODEL_PATH}")
        _ARTIFACT = json.loads(MODEL_PATH.read_text(encoding="utf-8"))
    return _ARTIFACT


class CandidatePayload(BaseModel):
    questionId: str
    features: List[float] = Field(..., min_length=len(FEATURE_NAMES), max_length=len(FEATURE_NAMES))


class RankRequest(BaseModel):
    userId: str
    candidates: List[CandidatePayload] = Field(..., max_length=500)


class RankedScore(BaseModel):
    questionId: str
    score: float


class RankResponse(BaseModel):
    algorithmVersion: str
    scores: List[RankedScore]


@app.get("/health")
def health() -> dict:
    artifact = load_artifact()
    return {
        "status": "ok",
        "algorithmVersion": artifact.get("algorithm_version", "gbdt-v1.0.0"),
        "modelType": artifact.get("model_type", "gbdt_binary"),
    }


@app.post("/rank", response_model=RankResponse)
def rank(req: RankRequest) -> RankResponse:
    try:
        artifact = load_artifact()
    except Exception as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc

    scored = [
        RankedScore(
            questionId=item.questionId,
            score=round(float(predict_artifact(artifact, item.features)), 6),
        )
        for item in req.candidates
    ]
    return RankResponse(
        algorithmVersion=str(artifact.get("algorithm_version", "gbdt-v1.0.0")),
        scores=scored,
    )
