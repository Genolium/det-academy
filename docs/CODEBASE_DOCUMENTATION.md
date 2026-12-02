# DET Academy — Техническая документация кодовой базы

Документация описывает архитектуру, модули, API, схему базы данных, модель безопасности и процессы эксплуатации платформы **DET Academy** (подготовка к Duolingo English Test).

---

## 1. Архитектура системы

Платформа построена по многослойной схеме:

- **Edge / Reverse Proxy (`nginx/`)** — TLS-терминация, HSTS, rate limiting (`auth_zone`, `api_zone`, `directus_zone`), маршрутизация `/api/` на Go backend, `/` на Next.js, изоляция `/api/v1/metrics` только для loopback.
- **Frontend (`src/`, Next.js 16 App Router + React 19 + TypeScript + Tailwind CSS v4 + Zustand)** — SSR/ISR публичных страниц (SEO, вузы, теория, словарь), защищённый клиентский кабинет, адаптивный тренажёр 13 этапов DET, PvP-арена (WebSocket), офлайн-очереди и Service Worker (`public/sw.js`).
- **Backend (`backend/`, Go 1.26 + Chi v5)** — REST API + WebSocket-хаб, аутентификация (HttpOnly JWT + rotating refresh tokens + OAuth2/OIDC), адаптивный движок CAT/IRT, гибридный ML-рекомендатель упражнений (`EmbeddedMLRanker` + опциональный `RemoteHTTPRanker`), асинхронная очередь AI-оценки эссе/речи, аналитика, калибровка, когорты преподавателей, рассылки, лимиты и фоновая очистка.
- **ML Recommender (`ml/`, Python 3.12 + NumPy + FastAPI)** — офлайн-обучение и 5-fold `GroupKFold`-оценка GBDT/LogReg (`train_and_eval.py`), экспорт анонимизированных данных по согласию (`export_postgres_dataset.py`) и опциональный HTTP-микросервис ранжирования (`service.py`, `docker compose --profile ml`).
- **Persistence (`PostgreSQL 16` + in-memory fallback для тестов)** — схема в `backend/db/init.sql` и 48 SQL-миграций (`003`–`050`), плюс локальное/S3-хранилище аудио (`DiskStore` / `S3Store` с поддержкой `Localizer`) и кэш TTS.
- **CMS (`Directus`)** — управление контентом (теория, банк вопросов, вузы, баннеры), проксируется с того же origin через allowlist-маршрут `src/app/directus/[...path]/route.ts`.

```mermaid
flowchart TD
    Browser["Browser / PWA (Service Worker)"] -->|HTTPS| Nginx["Nginx Reverse Proxy"]
    Nginx -->|"/api/* + WS /api/v1/arena/ws"| GoAPI["Go Backend API (:18080)"]
    Nginx -->|"/* + /directus/*"| NextJS["Next.js 16 App (:13000)"]
    NextJS -->|"Allowlisted GET/HEAD"| Directus["Directus CMS (:18055)"]
    GoAPI --> PG["PostgreSQL 16"]
    Directus --> PG
    GoAPI --> Media["Media Volume / S3 Storage (Localizer)"]
    GoAPI -.->|"Optional RECOMMENDER_HTTP_URL"| ML["Python FastAPI Recommender (:18090)"]
    GoAPI --> AI["OpenAI-compatible LLM / YandexGPT"]
    GoAPI --> STT["Yandex SpeechKit STT + ffmpeg/ffprobe"]
    GoAPI --> TTS["Yandex SpeechKit TTS (immutable cache)"]
    GoAPI --> Mail["Yandex Postbox HTTPS / SMTP (STARTTLS/TLS) / Resend"]
    GoAPI --> Sentry["Sentry Observability"]
```

---

## 2. Карта модулей репозитория

### 2.1. Backend (`backend/`)

| Пакет / путь | Назначение | Ключевые файлы |
|---|---|---|
| `backend/cmd/server` | Точка входа, DI, роутер, запуск фоновых воркеров (`EvaluationQueue`, `DigestService`, `Janitor`, `ArenaHub`) и graceful shutdown через `sync.WaitGroup` + `context`. | `main.go` |
| `backend/internal/config` | Загрузка и валидация конфигурации из env, нормализация CORS origins, парсинг `TRUSTED_PROXY_CIDRS`, проверка секретов в production. | `config.go` |
| `backend/internal/models` | Доменные структуры: пользователи, сессии, вопросы, ответы, оценки, цели, ошибки, SRS, аналитика, калибровка, когорты. | `models.go`, `analytics.go`, `calibration.go`, `cohort.go` |
| `backend/internal/handlers` | HTTP- и WebSocket-обработчики, auth/role middleware, CSRF double-submit, Origin guard, rate limiting, Prometheus-метрики, TTS-кэш, загрузка/стриминг аудио. | `auth_handler.go`, `test_handler.go`, `study_handler.go`, `media_handler.go`, `tts_handler.go`, `arena_hub.go`, `admin_handler.go`, `analytics_handler.go`, `cohort_handler.go`, `security.go`, `csrf.go`, `middleware.go` |
| `backend/internal/service` | Бизнес-логика: Auth/OAuth2/OIDC (с cooldown-защитой JWKS), CAT/IRT/адаптивный подбор, очередь AI-оценок, расчёт баллов DET (10–160), план обучения и недельный график, SM-2 SRS, тетрадь ошибок, XP-лиги, аналитика (context-aware singleflight-кэш), калибровка (QWK/MAE/Pearson), когорты, еженедельный дайджест, Janitor. | `auth_service.go`, `cat_service.go`, `evaluation_queue.go`, `evaluator.go`, `study_service.go`, `analytics_service.go`, `calibration_service.go`, `cohort_service.go`, `limits.go`, `digest.go`, `janitor.go` |
| `backend/internal/service/recommender` | Гибридный ML-рекомендатель упражнений: извлечение 12 признаков (`features.go`), rule-based baseline, встроенный GBDT/LogReg (`embedded_ml.go` + `artifacts/model_v1.json`), HTTP-клиент с таймаутом и лимитом ответа (`http_client.go`), холодный старт и логирование откликов. | `service.go`, `features.go`, `embedded_ml.go`, `http_client.go`, `artifacts/model_v1.json` |
| `backend/internal/ai` | Клиент OpenAI-совместимых LLM, валидация JSON-ответов оценивания, SpeechKit STT с нарезкой через `ffmpeg`, акустический анализ речи (`ffprobe`/`ffmpeg` с проверкой NaN/Inf), SpeechKit TTS v1/v3. | `provider.go`, `speechkit.go`, `audio_analysis.go`, `tts.go`, `prompts.go`, `evaluation_validation.go` |
| `backend/internal/email` | Транспорты отправки писем: Yandex Cloud Postbox (AWS SigV4 HTTPS), SMTP (Implicit TLS или обязательный STARTTLS без отката в plaintext), Resend HTTP API, LogSender (dev fallback). | `sender.go`, `postbox.go`, `smtp.go` |
| `backend/internal/storage/blob` | Абстракция хранилища файлов: локальный диск (`DiskStore`) и S3-совместимое хранилище (`S3Store` с SigV4, presigned GET и `Localizer.MaterializeLocal` для STT/ffmpeg). | `store.go`, `s3.go` |
| `backend/internal/observability` | Интеграция с Sentry, перехват паник и приём клиентских ошибок с обрезкой и санитизацией. | `sentry.go` |
| `backend/internal/repository` | Интерфейсы репозиториев и две реализации: `postgres` (основная, с транзакциями, экранированием `LIKE`, UTC-датами, батчингом `ANY($1)` и advisory-lock мигратором) и `memory` (потокобезопасная с глубоким копированием для тестов). | `repository.go`, `postgres/*`, `memory/*` |
| `backend/db` | Базовая схема `init.sql`, 48 версионированных миграций `migrations/003_*.sql`–`050_*.sql` и SQL-сиды контента `03`–`10`. | `init.sql`, `migrations/*` |

### 2.1.1. ML Recommender (`ml/`)

| Файл | Назначение |
|---|---|
| `ml/features.py` | Единая схема 12 признаков (`FEATURE_NAMES`), валидация конечных значений (`math.isfinite`), детерминированный `baseline_score` и инференс JSON-артефакта (`predict_artifact`), синхронизированный с Go в пределах `1e-6`. |
| `ml/train_and_eval.py` | 5-fold `GroupKFold` бенчмарк Baseline vs L2 LogReg vs GBDT, tie-aware ROC-AUC, O(N log N) групповая оценка NDCG@10 и bootstrap ДИ, экспорт `model_v1.json` (`allow_nan=False`) и отчёта `docs/ML_RECOMMENDER_BENCHMARK.md`. |
| `ml/service.py` | Опциональный FastAPI-микросервис (`POST /rank`, `GET /health`) с потокобезопасной загрузкой модели, ASGI-лимитом тела 256 KiB, `FiniteFloat`-валидацией, отключённым Swagger в production и совместимостью контракта с Go `RemoteHTTPRanker`. |
| `ml/export_postgres_dataset.py` | Безопасный экспорт анонимизированных откликов по согласию (`calibration_consents.revoked_at IS NULL`) с передачей параметров БД через `PG*` env, обязательной солью `EXPORT_ANON_SALT` и `statement_timeout=30000`. |
| `ml/test_recommender.py` | Модульные тесты (`unittest`): отсутствие user-leakage, преимущество GBDT над baseline, совпадение batch/scalar инференса, отказ на `NaN`/`Inf` и tie-aware ROC-AUC. |

### 2.2. Frontend (`src/` и `public/`)

| Путь | Назначение | Ключевые файлы |
|---|---|---|
| `src/proxy.ts` | Next.js 16 Proxy: генерация per-request CSP nonce для защищённых разделов (`/dashboard`, `/test`, `/profile`, `/admin`, `/teacher`), маршрутизация локали `/en/*` и cookie `det_locale`. | `src/proxy.ts` |
| `src/app/` | Страницы App Router и Route Handlers: главная, кабинет, симулятор теста, практика, теория, словарь, каталог и карта вузов, PvP-арена, профиль, панель преподавателя, админка, проверка сертификата, OAuth callback. | `app/dashboard/`, `app/test/`, `app/arena/`, `app/admin/`, `app/teacher/`, `app/directus/[...path]/route.ts`, `app/api/institutions/duolingo/route.ts` |
| `src/lib/` | Единый HTTP-клиент с кросс-вкладочным refresh-lock (`navigator.locks`), работа с сессией и CSRF, офлайн-очереди (ответы теста, SRS), IndexedDB-черновики аудио, Web Audio/Speech TTS, акустический анализ произношения, безопасные URL. | `api.ts`, `auth-session.ts`, `directus.ts`, `directus-proxy.ts`, `response-outbox.ts`, `srs-outbox.ts`, `audioDraft.ts`, `useAudioRecorder.ts`, `tts.ts`, `sound.ts`, `pronunciationCapture.ts`, `safe-url.ts` |
| `src/store/` | Состояние приложения (Zustand): аутентификация, прогресс и план, тетрадь ошибок, настройки интерфейса, состояние активной попытки теста. | `useAuthStore.ts`, `useProgressStore.ts`, `useErrorNotebookStore.ts`, `useSettingsStore.ts`, `useTestStore.ts` |
| `src/components/` | UI-компоненты: контроллер 13 этапов DET (`TestController` + 13 компонентов заданий), карта вузов (`InstitutionsMap`), карточки SM-2 (`SrsFlashcards`), аналитика и калибровка админки, модалка авторизации, JSON-LD SEO. | `test-engine/*`, `dashboard/*`, `institutions/*`, `admin/*`, `auth/*`, `seo/JsonLd.tsx` |
| `public/sw.js` | Service Worker: офлайн-страница, ограниченный кэш статики/публичных страниц и пользовательски-изолированный кэш публичных API (с пропуском `/sw.js` и приватных маршрутов). | `public/sw.js` |

### 2.3. Инфраструктура, CI/CD и скрипты

| Путь | Назначение |
|---|---|
| `Dockerfile`, `backend/Dockerfile`, `docker-compose.yml` | Multi-stage Docker-образы (non-root `nextjs` / `appuser`), healthchecks, лимиты памяти, оркестрация `postgres`, `backend`, `frontend`, `directus`. |
| `nginx/det-academy.ru.conf`, `nginx/det-academy.ru.modern.conf` | Конфигурации reverse proxy для Nginx 1.24 (production) и Nginx 1.25+ (`http2 on`), проверяются через `scripts/validate_nginx_config.sh`. |
| `.github/workflows/` | `ci.yml` (lint, typecheck, content checks, Go race tests с Postgres, Playwright E2E, fullstack E2E, `npm audit`, `govulncheck`, `gitleaks`), `deploy.yml` (деплой по тегу `v*` с health gate и авто-откатом), `backup.yml` (ночной дамп БД + медиа, restore drill, AES-256 шифрование), `uptime.yml`. |
| `scripts/` | Деплой, preflight, бэкап/восстановление Postgres, валидация схемы и Nginx, генераторы/линтеры банка вопросов и словаря, калибровка и нагрузочное тестирование. |

---

## 3. Основные потоки данных

### 3.1. Аутентификация и безопасность сессий

1. **HttpOnly cookies + CSRF double-submit:**
   - При входе/регистрации/OAuth сервер выставляет `det_access` (HttpOnly, SameSite=Lax, 24 ч), `det_refresh` (HttpOnly, SameSite=Lax, 30 дн, ротация семьи токенов) и читаемую клиентом `det_csrf`.
   - Все изменяющие запросы (`POST`, `PUT`, `PATCH`, `DELETE`) при наличии cookie-сессии проверяются `CSRFMiddleware` (сравнение заголовка `X-CSRF-Token` и cookie `det_csrf` в constant time) и `OriginGuardMiddleware`.
   - `token_version` в `users` позволяет мгновенно инвалидировать все access-токены при смене пароля или критических операциях.
2. **Кросс-вкладочное обновление токена:**
   - `src/lib/api.ts` использует `navigator.locks` (`det-auth-refresh`) + single-flight promise, чтобы параллельные 401-ответы из нескольких вкладок не вызывали ложное срабатывание reuse-detection и отзыв семьи refresh-токенов.
3. **OAuth2 / OIDC (Google, VK ID, Yandex ID, Apple):**
   - Сервер создаёт одноразовую `oauth_transactions` запись (`state`, PKCE `code_verifier`, `nonce`, TTL 10 мин) в `/api/v1/auth/oauth/start`.
   - Callback на `/auth/callback` очищает URL через `history.replaceState` и передаёт `code` + `state` на backend, который обменивает код напрямую на стороне сервера.

### 3.2. Адаптивный симулятор теста (CAT) и AI-оценка

1. **Создание сессии (`POST /api/v1/test/sessions`):** сервер проверяет дневной лимит (`LimitGuard`), фиксирует дедлайн этапа и выдаёт первый набор заданий (контент очищен от правильных ответов).
2. **Ответы (`POST /api/v1/test/sessions/{id}/respond`):** проверяются принадлежность сессии, дедлайн (с grace period), и сервер сам выставляет `raw_score` для закрытых заданий. Клиент дополнительно буферизует ответы в `src/lib/response-outbox.ts`.
3. **Аудио-ответы (`POST /api/v1/test/sessions/{id}/audio`):** загружается multipart-файл (проверка размера и magic bytes), сохраняется через `MediaHandler` и ставится задача в `evaluation_jobs`.
4. **Фоновая очередь (`EvaluationQueue`):**
   - Воркеры забирают задания с lease (`FOR UPDATE SKIP LOCKED`), для Speaking выполняют `SpeechKitTranscriber` (`ffmpeg` с `-protocol_whitelist file,pipe` и таймаутом 45 с) и `ai.AnalyzeSpeech` (`ffprobe`/`ffmpeg`), затем оценивают ответ через LLM (`AIProvider`) с валидацией рубрик и fallback на детерминированный `Evaluator`.
   - Зависшие задачи освобождаются по истечении lease; временные сбои повторяются с экспоненциальным backoff.
5. **Завершение (`POST /api/v1/test/sessions/{id}/complete`):** идемпотентный расчёт 4 интегрированных саббаллов (Literacy, Comprehension, Production, Conversation) и общего балла DET (10–160) с доверительным интервалом, выпуск сертификата при выполнении условий полноты.

### 3.3. Индивидуальный план, SRS и Аналитика

- **Дашборд (`GET /api/v1/user/dashboard`):** агрегирует streak (с учётом `utc_offset_minutes`), прогресс теории, завершённые попытки, план обучения, лучший WPM и тетрадь ошибок за один HTTP-запрос.
- **SRS (SM-2):** хранится на сервере (`srs_cards`, `srs_stats`), а на клиенте (`SrsFlashcards` + `srs-outbox.ts`) работает офлайн-очередь синхронизации.
- **Админ-аналитика (`AnalyticsService`):** однополётное (singleflight) кэширование на 45 с с защитой от паник и отвязкой контекста от первого клиента.

---

## 4. Сводка API (`backend/cmd/server/main.go`)

| Группа | Основные эндпоинты | Доступ |
|---|---|---|
| **Health & Metrics** | `GET /api/v1/health`, `GET /api/v1/ready`, `GET /api/v1/metrics` | Публично (`metrics` — только loopback / `METRICS_TOKEN`) |
| **Auth & OAuth** | `POST /api/v1/auth/{register,login,logout,refresh,oauth/start,oauth,verify-email,forgot-password,reset-password,password}`, `GET /api/v1/auth/me`, `PATCH /api/v1/auth/profile`, `GET/POST/DELETE /api/v1/auth/providers*` | Публичные / Auth + CSRF + RateLimit |
| **Test Simulator** | `POST /api/v1/test/sessions`, `GET /api/v1/test/sessions/{me,id,id/review,id/evaluations}`, `POST /api/v1/test/sessions/{id}/{respond,stage-complete,complete,audio}`, `GET /api/v1/media/{id}` | Auth + CSRF + RateLimit (`audio`: 20 req/min) |
| **Study, SRS & User** | `GET /api/v1/user/{dashboard,plan,plan/weekly,goals,report/weekly,analytics/skills,errors,srs,streak,xp,limits,placement,mastery,sessions,export,shortlist,email-preferences,research-consent,cohorts}`, `GET /api/v1/recommendations`, `POST/PUT/PATCH/DELETE` мутации | Auth + CSRF |
| **Theory, Vocab, Catalog** | `GET /api/v1/theory/{catalog,progress}`, `POST /api/v1/theory/toggle`, `GET /api/v1/vocabulary`, `GET /api/v1/institutions*`, `GET /api/v1/banners`, `GET /api/v1/certificates/{id}`, `GET /api/v1/tts` | Публично (кроме progress/toggle) |
| **Arena PvP** | `GET /api/v1/arena/leaderboard`, `WS /api/v1/arena/ws` | Leaderboard публично; WS — Auth + Origin check |
| **Teacher Cohorts** | `GET/POST /api/v1/teacher/cohorts*`, `POST /api/v1/teacher/evaluations/{id}/review` | Auth (`editor`/`admin`/`superadmin`) |
| **Admin & Calibration** | `GET/POST/PUT/PATCH/DELETE /api/v1/admin/{stats,ai-usage,users,sessions,banners,questions,vocabulary,analytics/*,calibration/*}` | Auth (`admin`/`superadmin`) |
| **Client Telemetry** | `POST /api/v1/client-errors`, `GET/POST /api/v1/email/unsubscribe` | Публично (RateLimit / HMAC-подпись) |

---

## 5. Ключевые переменные окружения

Полный шаблон находится в [`.env.example`](../.env.example). Критические группы:

- **Безопасность и БД:** `ENV=production`, `DATABASE_URL`, `JWT_SECRET` (>= 32 байт), `ALLOWED_ORIGINS`, `TRUSTED_PROXY_CIDRS`, `METRICS_TOKEN`, `DIGEST_UNSUBSCRIBE_SECRET`.
- **AI / Речь / ML:** `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL`, `AI_FOLDER_ID`, `AI_STT_ENABLED`, `AI_STT_PROVIDER`, `AI_TTS_ENABLED`, `AI_TTS_PROVIDER`, `MEDIA_UPLOAD_DIR`, `MEDIA_S3_BUCKET`/`MEDIA_S3_ACCESS_KEY`/`MEDIA_S3_SECRET_KEY`, `RECOMMENDER_HTTP_URL`, `RECOMMENDER_MODEL_PATH`, `EXPORT_ANON_SALT`.
- **Почта:** `POSTBOX_ACCESS_KEY`/`POSTBOX_SECRET_KEY` (приоритетно) или `SMTP_HOST`/`SMTP_USERNAME`/`SMTP_PASSWORD` или `RESEND_API_KEY`, плюс `PUBLIC_APP_URL`.
- **OAuth:** `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET`, `VK_CLIENT_ID`, `YANDEX_CLIENT_ID`/`YANDEX_CLIENT_SECRET`, `APPLE_CLIENT_ID`/`APPLE_TEAM_ID`/`APPLE_KEY_ID`/`APPLE_PRIVATE_KEY`.
- **Frontend, CMS & Analytics:** `NEXT_PUBLIC_API_URL`, `NEXT_PUBLIC_API_SAME_ORIGIN`, `DIRECTUS_INTERNAL_URL`, `DIRECTUS_TOKEN`, `NEXT_PUBLIC_TTS_PROVIDER`, `NEXT_PUBLIC_YM_ENABLED`, `NEXT_PUBLIC_YM_ID`, `NEXT_PUBLIC_YM_CONSENT_MODE` (`always` или `consent`).

---

## 6. Локальный запуск и проверки

```bash
# 1. Установка зависимостей фронтенда
npm ci

# 2. Проверка типов, линтера, контента и сборки фронтенда
npm run typecheck
npm run lint
npm run test:phonemes
npm run build

# 3. Проверка и тестирование backend (требуется Go 1.26+ или Docker)
cd backend
go vet ./...
go test -race ./... -count=1

# 4. Проверка и тестирование Python ML модуля
python -m unittest discover -s ml -p "test_*.py" -v

# 5. Запуск полного стека в Docker (с опциональным ML-сервисом: --profile ml)
docker compose up -d --build
```

См. также эксплуатационные руководства: [`docs/RUNBOOK.md`](RUNBOOK.md), [`docs/backup.md`](backup.md), [`docs/external-integrations.md`](external-integrations.md), [`docs/ML_RECOMMENDER_BENCHMARK.md`](ML_RECOMMENDER_BENCHMARK.md) и отчёты аудита [`docs/CODE_AUDIT_AND_OPTIMIZATION_2026-11-27.md`](CODE_AUDIT_AND_OPTIMIZATION_2026-11-27.md) и [`docs/CODE_AUDIT_AND_OPTIMIZATION_2026-12-02.md`](CODE_AUDIT_AND_OPTIMIZATION_2026-12-02.md).
