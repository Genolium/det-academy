FROM python:3.12-slim

WORKDIR /app

COPY ml/requirements.txt ./requirements.txt
RUN pip install --no-cache-dir -r requirements.txt

COPY ml/features.py ml/service.py ./
COPY backend/internal/service/recommender/artifacts/model_v1.json ./model_v1.json

RUN useradd --system --uid 1001 mluser
USER mluser

ENV RECOMMENDER_MODEL_PATH=/app/model_v1.json
EXPOSE 8090

HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
  CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8090/health')" || exit 1

CMD ["uvicorn", "service:app", "--host", "0.0.0.0", "--port", "8090"]
