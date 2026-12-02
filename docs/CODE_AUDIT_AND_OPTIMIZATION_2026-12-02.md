# Отчёт по модульному аудиту, безопасности и оптимизации DET Academy (2026-12-02)

## 1. Охват аудита

Проведён последовательный аудит всех 6 модулей кодовой базы (**246 исходных файлов**) после обновления ветки `master` (`1a21130`):

1. **Go Entrypoint, Config & Handlers** (`backend/cmd/server`, `backend/internal/config`, `backend/internal/handlers`)
2. **Go Services, AI, Email, S3 Blob Storage & ML Recommender** (`backend/internal/service`, `backend/internal/ai`, `backend/internal/email`, `backend/internal/storage/blob`, `backend/internal/service/recommender`)
3. **Go Repositories & SQL Migrations** (`backend/internal/repository/postgres`, `backend/internal/repository/memory`, `backend/db`)
4. **Python ML Recommender Pipeline** (`ml/`)
5. **Next.js Core, State Stores, Audio/Speech Libs & Directus Proxy** (`src/lib`, `src/store`, `src/app/directus`, `src/proxy.ts`)
6. **UI Components, Service Worker, Ops Scripts, Nginx, Docker & CI/CD** (`src/components`, `src/app`, `public/sw.js`, `scripts/`, `nginx/`, `docker-compose.yml`, `.github/workflows/`)

Зависимости фронтенда проверены через `npm audit --omit=dev --audit-level=moderate` (**0 уязвимостей**), выполнен поиск утечек секретов по отслеживаемым файлам (**0 утечек**).

---

## 2. Критические и высокоприоритетные исправления

### 2.1. Backend: Хранилище, Очередь оценок, Auth, Handlers и Безопасность
- **[Critical] S3-хранилище ↔ `EvaluationQueue` (`storage/blob/store.go`, `storage/blob/s3.go`, `service/evaluation_queue.go`, `handlers/media_handler.go`, `cmd/server/main.go`):**
  - Введён интерфейс `blob.Localizer` и реализован `S3Store.MaterializeLocal(ctx, objectKey)` с аутентифицированным SigV4 GET и потоковой записью во временный файл с жёстким лимитом 50 MiB и гарантированной очисткой `defer cleanup()`.
  - `EvaluationQueue` теперь локализует S3-объекты перед передачей в `Transcriber.Transcribe` и `ai.AnalyzeSpeech`.
- **Порядок акустического анализа и санитизация ошибок (`service/evaluation_queue.go`, `ai/audio_analysis.go`):**
  - `ai.AnalyzeSpeech` выполняется до `EvaluateSpeaking`; измеренная `ffprobe`/`ffmpeg` длительность (`0 < DurationSec <= 3600`) используется вместо клиентской `SpeakingDuration`, а `probeDuration` отбрасывает `NaN`/`Inf`/`<= 0`.
  - Внутренние ошибки LLM/STT больше не сохраняются в `evaluation.LastError` (полный текст пишется в серверный лог, клиенту отдаётся безопасное сообщение).
  - Метод `fail()` использует независимый контекст `context.WithTimeout(context.Background(), 5*time.Second)` и при graceful shutdown возвращает задачу в очередь с задержкой 5 с, не переводя её в `permanently_failed`.
- **Защита SMTP от plaintext-отката (`email/smtp.go`, `email/smtp_test.go`):**
  - В не-ImplicitTLS режиме требуется `STARTTLS`; при его отсутствии клиент отказывается отправлять учётные данные и письма (добавлен явный флаг `AllowInsecurePlaintext` только для тестового фейкового SMTP-сервера и регрессионный тест).
- **Устранение nil-panic и дублирования запросов (`service/study_service.go`):**
  - `GetWeeklyStudyPlan` теперь вызывает `s.GetGoals(ctx, userID)`, устраняя разыменование `nil`-указателя при отсутствии настроенных целей и пробрасывая реальные ошибки БД.
  - `GetDashboard` передаёт предзагруженные сессии, прогресс теории и ошибки во внутренний `buildStudyPlanWithData`, сокращая число SQL-запросов с 11 до 8 на каждый визит в кабинет.
- **Устранение утечки внутренних ошибок и жёсткая валидация загрузки аудио (`handlers/auth_handler.go`, `handlers/study_handler.go`, `handlers/media_handler.go`, `cmd/server/main.go`):**
  - Добавлен `sanitizeClientError` и применён во всех хендлерах `AuthHandler` и `StudyHandler` вместо возврата `err.Error()`.
  - При сбое выпуска refresh-токена `setSessionCookies` явно очищает `det_refresh` cookie (исключена фиксация старого refresh-токена предыдущего аккаунта).
  - `POST /api/v1/test/sessions/{id}/audio` защищён `RateLimitMiddleware(20, time.Minute)`.
  - `MediaHandler` выводит канонический MIME и расширение файла строго из magic bytes (`detectAudioFormat`), а `normalizeMediaMIME` переведён на явный allowlist без байтового среза UTF-8.
- **Защита прокси-заголовков, rate limiter и WebSocket (`handlers/tts_handler.go`, `handlers/security.go`, `handlers/arena_hub.go`):**
  - `ClientIP` объединяет все значения `r.Header.Values("X-Forwarded-For")` через запятую, закрывая спуфинг через дублирующиеся заголовки.
  - Очистка карты rate-limiter при заполнении `maxBuckets` ограничена частотой не чаще 1 раза в секунду (O(1) fail-fast под IP-флудом).
  - `ArenaHub.GetLeaderboard` больше не кэширует пустой срез при сбое БД; `HandleWebSocket` ограничивает DB-запросы 3-секундным контекстом, троттлит `join_queue` и корректно закрывает writer-горутину по `h.hub.done`.
- **Singleflight, JWKS DoS, валидация `NaN`/`Inf` и оптимизация CAT (`service/auth_service.go`, `service/analytics_service.go`, `service/cat_service.go`, `service/evaluator.go`, `service/recommender/*`):**
  - В `fetchAppleKeys` добавлен 60-секундный cooldown и coalescing-мьютекс для защиты от DoS по неизвестному `kid`.
  - `AnalyticsService` переведён с `sync.WaitGroup` на `chan struct{}` + `select` по `ctx.Done()`, освобождая горутины отменённых HTTP-запросов.
  - В `extractUserText` и `EvaluateSpeaking` добавлена проверка `NaN`/`Inf`/диапазона `0..3600` для `durationSec`.
  - В `completeSessionLocked` устранены 30–45 N+1 SQL-запросов под блокировкой сессии за счёт индексации `assignments` в карту и удаления дублирующего запроса `GetAllAssignedQuestions`; использован `time.Now().UTC()`.
  - `RemoteHTTPRanker` ограничивает чтение ответа через `io.LimitReader(resp.Body, 2<<20)`, а `recommender.Service` логирует сбои загрузки контекста и прерывает выполнение при `ctx.Err()`.

### 2.2. PostgreSQL и In-Memory репозитории
- **Экранирование `LIKE`-метасимволов (`repository/postgres/postgres.go`):** добавлена функция `escapeLike` и `ESCAPE '\'` во всех поисковых запросах (`UserRepo.ListAll`, `InstitutionRepo.List`, `VocabularyRepo.List`, `VocabularyRepo.CountFiltered`).
- **Целостность FK при upsert ответов (`postgres.go`, `cat_service.go`):** `SessionRepo.RecordResponse` возвращает `RETURNING id` в `resp.ID`, а `CATService` связывает `SetEvaluationResponseID` с `resp.ID`.
- **Часовые пояса UTC (`postgres.go`, `cohort.go`):** `CURRENT_DATE` и локальные сравнения в `CleanupExpiredData` и `ListCohortsByTeacher` заменены на `(NOW() AT TIME ZONE 'UTC')::date - 7`.
- **Устранение N+1 и ограничение выборок (`cohort.go`, `analytics.go`, `migrate.go`, `memory/recommendations.go`):**
  - `ListStudentCohorts` переведён с 2N+1 запросов на два пакетных запроса с `= ANY($1)` (`pq.Array`).
  - `AnalyticsFeatures` ограничивает `limit <= 100`; `AnalyticsRetention` ограничивает CTE `max_activity` только пользователями выбранной когорты.
  - `RunMigrations` нормализует путь (`filepath.Clean`) и ограничивает выполнение 2-минутным таймаутом.
  - `memory/recommendations.go` выполняет глубокое копирование `TopSignals` и `FeaturesSummary`.

### 2.3. Python ML Recommender (`ml/`)
- **Синхронизация контракта Go ↔ Python (`ml/service.py`):** выровнены поля `/rank` (`question_id` / `questionId`, опциональный `user_id`, ответ `{"algorithm_version", "scores": {...}}`), добавлена потокобезопасная загрузка артефакта (`threading.Lock` + `lifespan`), ASGI-ограничитель тела 256 KiB, `FiniteFloat`, отключение `/docs` без `ML_ENABLE_DOCS=true` и санитизация ошибок 503.
- **Защита от `NaN`/`Inf` и выход за границы (`ml/features.py`):** валидация длины и конечности всех 12 признаков (`_validate_features`), проверка индекса признака и глубины дерева в `eval_tree`.
- **Математическая точность и O(N log N) оценка (`ml/train_and_eval.py`):** `roc_auc` корректно вычисляет mid-ranks при равных скорах, `evaluate_ranking` и `bootstrap_ndcg_diff` ускорены с O(U×N) до O(N log N) через `argsort` + `split`, `assert` заменён на `RuntimeError`, добавлен `allow_nan=False`.
- **Безопасный экспорт БД (`ml/export_postgres_dataset.py`):** запрет передачи пароля в `argv` (переход на `PG*` env + валидация схемы URL), обязательная соль `EXPORT_ANON_SALT` (>= 16 символов), `-X -v ON_ERROR_STOP=1`, `UTF-8`, `timeout=60`, `statement_timeout=30000`.

### 2.4. Next.js Фронтенд, Аудио, Directus Proxy и Инфраструктура
- **Гонки авторизации и утечки данных между аккаунтами (`src/lib/api.ts`, `src/store/useAuthStore.ts`, `src/lib/audioDraft.ts`, `src/store/useErrorNotebookStore.ts`, `src/store/useProgressStore.ts`, `src/lib/auth-session.ts`, `src/lib/srs-outbox.ts`):**
  - В `refreshSession()` и `navigator.locks.request` добавлены таймауты 10 с (`AbortController`).
  - В `useAuthStore` добавлен монотонный счётчик `authGeneration`, исключающий перезапись свежего `login` завершающимся `checkAuth`.
  - В `audioDraft.ts` добавлены `onblocked`, `tx.onabort` и `clearAllAudioDrafts()`, вызываемая при выходе/сбросе сессии.
  - В `useErrorNotebookStore` и `useProgressStore` добавлены проверки `activeUserId`/`userId` после всех `await` и проверка `Array.isArray`.
  - В `srs-outbox.ts` добавлен `submitInFlight` для дедупликации параллельного `flushSRSOutbox`.
- **Аудио, DSP-оптимизация (3×) и таймеры UI (`src/lib/sound.ts`, `src/lib/tts.ts`, `src/lib/pronunciation.ts`, `src/lib/useAudioRecorder.ts`, `src/lib/pronunciationAnalysis.ts`, `src/lib/pronunciationCapture.ts`, `src/app/arena/page.tsx`, `src/app/practice/page.tsx`, `src/components/*`):**
  - `pronunciationCapture.ts` + `pronunciationAnalysis.ts` вычисляют `frameLevels` ровно один раз вместо трёх проходов (ускорение клиентского анализа речи в 3 раза).
  - В `tts.ts` (8 с) и `pronunciation.ts` (5 с) добавлены таймауты `fetch`; в `useAudioRecorder.ts` устранены утечка таймера и дублирование `stopRecording`; добавлен `sound.stopSpeech()` на размонтировании `ServerAssignmentDrill`.
  - Исправлены очистка таймеров арены на `onerror`/`onclose`, кнопка сброса `PracticeStrictTimer`, защита черновика `hasDraftRef` в `ReadThenSpeak`/`SpeakAboutPhoto`, ограниченный последовательный polling в `TestResultModal`, обработка ошибок в `UniversityMatchWidget` и параллельная загрузка с `loadRequestIdRef` в `AdminDashboard`.
- **Directus Proxy, Service Worker, Скрипты, Nginx, Docker и CI (`src/app/directus/[...path]/route.ts`, `src/lib/directus-proxy.ts`, `public/sw.js`, `scripts/*`, `nginx/*`, `docker-compose.yml`, `.github/workflows/*`):**
  - Отмена `response.body` на всех ранних выходах Directus Proxy, CSP `default-src 'none'; sandbox` и `Content-Disposition: attachment` для PDF/бинарных ассетов, блокировка фильтрации по внутренним полям Directus.
  - Service Worker проверяет `!isSensitiveResponse(response)` для статики и ограничивает размер API-кэша (`MAX_API_ENTRIES = 60`).
  - В `scripts/calibration_export.py` декодирование URL выполняется до `basename` с проверкой `is_relative_to` и передачей БД через `PG*` env; в `scripts/audit_media_orphans.sh` применён `grep -F -qx --` и `psql -v id=...`.
  - В `nginx/det-academy.ru.conf` и `nginx/det-academy.ru.modern.conf` усилен HTTPS-блок `www.det-academy.ru` (`TLSv1.2/1.3`, шифры, HSTS, `server_tokens off`).
  - В `docker-compose.yml` исправлена переменная `RECOMMENDER_MODEL_PATH: "/app/model_v1.json"` и добавлен `healthcheck` для `directus`.
  - В `.github/workflows/uptime.yml` добавлен `permissions: {}`, в `backup.yml` — строгая валидация формата `STAMP` и поддержка pinned `DEPLOY_SSH_KNOWN_HOSTS`.
