"""Optional FastAPI ML ranking microservice (activated via docker compose --profile ml).

Serves the same versioned model_v1.json artifact over HTTP so the Go backend can
either run in-process (default, 0 extra RAM) or delegate to this microservice via
RECOMMENDER_HTTP_URL with automatic fallback.
"""

from __future__ import annotations

import json
import logging
import os
import threading
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Any, Dict, List, Optional

from fastapi import FastAPI, HTTPException
from fastapi.responses import JSONResponse
from pydantic import AliasChoices, BaseModel, ConfigDict, Field, FiniteFloat

from features import FEATURE_NAMES, predict_artifact

logger = logging.getLogger("det_recommender")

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
MAX_REQUEST_BODY_BYTES = 256 * 1024  # 256 KiB cap for /rank payloads

_ARTIFACT_LOCK = threading.Lock()
_ARTIFACT: dict[str, Any] | None = None


def load_artifact() -> dict[str, Any]:
    global _ARTIFACT
    if _ARTIFACT is not None:
        return _ARTIFACT
    with _ARTIFACT_LOCK:
        if _ARTIFACT is None:
            if not MODEL_PATH.is_file():
                raise RuntimeError("model artifact is not available")
            loaded = json.loads(MODEL_PATH.read_text(encoding="utf-8"))
            if not isinstance(loaded, dict):
                raise RuntimeError("invalid model artifact structure")
            _ARTIFACT = loaded
        return _ARTIFACT


@asynccontextmanager
async def lifespan(_app: FastAPI):
    try:
        load_artifact()
    except Exception as exc:
        logger.warning("ML artifact failed eager load at startup: %s", exc)
    yield


ENABLE_DOCS = os.environ.get("ML_ENABLE_DOCS", "").strip().lower() == "true"
app = FastAPI(
    title="DET Academy ML Recommender",
    version="1.0.0",
    lifespan=lifespan,
    docs_url="/docs" if ENABLE_DOCS else None,
    redoc_url="/redoc" if ENABLE_DOCS else None,
    openapi_url="/openapi.json" if ENABLE_DOCS else None,
)


class MaxBodySizeMiddleware:
    """Pure ASGI body-size limiter preventing oversized JSON requests."""

    def __init__(self, asgi_app: Any, max_bytes: int = MAX_REQUEST_BODY_BYTES) -> None:
        self.app = asgi_app
        self.max_bytes = max_bytes

    async def __call__(self, scope: dict[str, Any], receive: Any, send: Any) -> None:
        if scope.get("type") != "http":
            await self.app(scope, receive, send)
            return

        for key, value in scope.get("headers") or ():
            if key == b"content-length":
                try:
                    if int(value) > self.max_bytes:
                        response = JSONResponse(status_code=413, content={"detail": "request body too large"})
                        await response(scope, receive, send)
                        return
                except ValueError:
                    pass

        received = 0
        body_too_large = False

        async def limited_receive() -> dict[str, Any]:
            nonlocal received, body_too_large
            message = await receive()
            if message.get("type") == "http.request":
                chunk = message.get("body", b"")
                received += len(chunk)
                if received > self.max_bytes:
                    body_too_large = True
                    raise ValueError("request body too large")
            return message

        try:
            await self.app(scope, limited_receive, send)
        except ValueError:
            if body_too_large:
                response = JSONResponse(status_code=413, content={"detail": "request body too large"})
                await response(scope, receive, send)
                return
            raise


app.add_middleware(MaxBodySizeMiddleware, max_bytes=MAX_REQUEST_BODY_BYTES)


class CandidatePayload(BaseModel):
    model_config = ConfigDict(extra="ignore", populate_by_name=True)

    question_id: str = Field(
        ...,
        validation_alias=AliasChoices("question_id", "questionId"),
        min_length=1,
        max_length=128,
    )
    features: List[FiniteFloat] = Field(
        ...,
        min_length=len(FEATURE_NAMES),
        max_length=len(FEATURE_NAMES),
    )


class RankRequest(BaseModel):
    model_config = ConfigDict(extra="ignore", populate_by_name=True)

    user_id: Optional[str] = Field(
        default=None,
        validation_alias=AliasChoices("user_id", "userId"),
        max_length=128,
    )
    candidates: List[CandidatePayload] = Field(..., min_length=1, max_length=500)


class RankResponse(BaseModel):
    algorithm_version: str
    scores: Dict[str, float]


@app.get("/health")
def health() -> dict[str, str]:
    try:
        artifact = load_artifact()
    except Exception as exc:
        logger.error("health check failed: %s", exc)
        raise HTTPException(status_code=503, detail="model artifact unavailable") from exc
    return {
        "status": "ok",
        "algorithm_version": str(artifact.get("algorithm_version", "gbdt-v1.0.0")),
        "model_type": str(artifact.get("model_type", "gbdt_binary")),
    }


@app.post("/rank", response_model=RankResponse)
def rank(req: RankRequest) -> RankResponse:
    try:
        artifact = load_artifact()
    except Exception as exc:
        logger.error("rank failed to load artifact: %s", exc)
        raise HTTPException(status_code=503, detail="model artifact unavailable") from exc

    scores: Dict[str, float] = {}
    for item in req.candidates:
        try:
            score = round(float(predict_artifact(artifact, item.features)), 6)
        except ValueError as exc:
            raise HTTPException(status_code=422, detail=str(exc)) from exc
        scores[item.question_id] = score

    return RankResponse(
        algorithm_version=str(artifact.get("algorithm_version", "gbdt-v1.0.0")),
        scores=scores,
    )
