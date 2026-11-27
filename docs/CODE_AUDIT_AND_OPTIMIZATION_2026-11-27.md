# Полный аудит модулей, безопасности и оптимизации (2026-11-27)

Отчёт составлен по результатам обновления репозитория до последнего коммита `c911f3a` и последовательного анализа всех модулей проекта (**Backend Go**, **PostgreSQL / Memory репозитории**, **AI / Email / Storage интеграции**, **Next.js Proxy & Route Handlers**, **Frontend Stores & Hooks & Components**, **Service Worker**, **Nginx & Docker & CI/CD**).

---

## 1. Исправленные ошибки, уязвимости и оптимизации

### Модуль 1 — Backend Entrypoint, Config & Graceful Shutdown
- **[Утечка ресурсов / Гонка при завершении] `backend/cmd/server/main.go`, `backend/internal/handlers/arena_hub.go`:**
  - *Проблема:* `arenaHub.Run()` не принимал `context.Context` и не останавливался при завершении сервера (утечка горутины хаба и 2-секундного тикера); `digestService.Run` и `service.RunJanitor` не отслеживались перед `defer store.Close()`, что создавало гонку с закрытием пула БД; `h.hub.unregister <- client` мог заблокироваться навсегда после остановки хаба.
  - *Исправление:* Добавлен `ArenaHub.RunWithContext(ctx)` с каналом `done`, корректным закрытием комнат/клиентов и неблокирующей отправкой в `register`/`unregister`. В `main.go` все 4 фоновых воркера отслеживаются через `sync.WaitGroup` с ожиданием до `store.Close()`.

### Модуль 2 — Backend HTTP Handlers, Security, Rate Limiting & WebSocket
- **[Уязвимость целостности / Валидация] `backend/internal/handlers/arena_hub.go`:**
  - *Проблема:* В `join_queue` клиент мог передавать произвольный `PlayerELO` (до 3000); в `player_progress` значения `ProgressPct`, `CurrentWPM` и `Accuracy` (включая `NaN`/`Inf`/отрицательные) пересылались сопернику без проверки.
  - *Исправление:* При наличии `sessionRepo` рейтинг ELO вычисляется на сервере по лучшему завершённому mock-тесту (с безопасным диапазоном fallback `1000..2200`); `player_progress` строго валидируется и ограничивается (`0..100`, `0..300`, `0..1`, отсев `NaN`/`Inf`).
- **[Производительность / DoS по памяти] `backend/internal/handlers/security.go`:**
  - *Проблема:* In-memory fallback `rateLimiter.allow` выполнял `O(N)` полный обход map под глобальным mutex на каждом запросе и не ограничивал число бакетов; `MetricsMiddleware` формировал JSON-строку через `%q`, что для управляющих байтов даёт `\xNN` (невалидный JSON).
  - *Исправление:* Очистка просроченных бакетов переведена на периодический sweep с верхним лимитом `maxRateLimitBuckets = 10000`; структурированный лог `MetricsMiddleware` сериализуется через `encoding/json.Marshal`.
- **[Кодировка UTF-8 / Отсутствие валидации] `backend/internal/handlers/client_error_handler.go`:**
  - *Проблема:* Обрезка `payload.Stack[:8000]` резала по байтам и могла повредить многобайтовые UTF-8 символы (кириллицу); поля `URL` и `UserAgent` не были ограничены по длине.
  - *Исправление:* Введена руно-безопасная обрезка `truncateUTF8`, проверка длины `Message` по рунам, ограничение `URL` (1024 B) и `UserAgent` (512 B).
- **[Утечка файлов / Гонка отмены] `backend/internal/handlers/tts_handler.go`:**
  - *Проблема:* При ошибке `os.Rename` временный файл `tts-*` оставался на диске; отмена запроса первым клиентом отменяла общий синтез для всех ожидающих клиентов.
  - *Исправление:* При ошибке `os.Rename` временный файл удаляется; синтез выполняется с отвязанным ограниченным контекстом `context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second)`.

### Модуль 3 — Backend Services (Auth, Analytics, CAT, Study)
- **[Дедлок при панике / Гонка отмены] `backend/internal/service/analytics_service.go`:**
  - *Проблема:* В `AnalyticsService.cached` при панике внутри `load()` не выполнялись `delete(s.inflight, key)` и `fl.wg.Done()`, что навсегда блокировало ожидающие горутины; отмена контекста первого вызывающего прерывала загрузку для остальных.
  - *Исправление:* Очистка `inflight` и `fl.wg.Done()` гарантированы через `defer`; загрузка выполняется в `context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)` с быстрой проверкой `ctx.Err()` на входе.
- **[Безопасность / Валидация / Кодировка UTF-8] `backend/internal/service/auth_service.go`:**
  - *Проблема:* `LinkSocialAccount` сохранял `resolvedAvatar` без проверки `validateSafeHTTPURL`; `validatePassword` проверял минимальную длину в байтах вместо рун; `fetchAppleKeys` не ограничивал длину RSA-экспоненты `E` (`len(exponentBytes) > 4` -> переполнение `int`) и использовал локальное `time.Now()`; `IssueRefreshToken` резал `UserAgent[:220]` по байтам.
  - *Исправление:* Добавлена проверка `validateSafeHTTPURL(resolvedAvatar)`, `utf8.RuneCountInString(password) < 8`, защита `len(exponentBytes) > 4`, `time.Now().UTC()` и UTF-8-безопасная `truncateUTF8`.
- **[Кодировка UTF-8] `backend/internal/service/cat_service.go`:**
  - *Проблема:* `userAnswer[:1000]` и `userAnswer[:500]` могли рассечь многобайтовый UTF-8 символ (ошибка валидации UTF-8 в PostgreSQL).
  - *Исправление:* Заменено на `truncateUTF8`.
- **[Часовые пояса / Мёртвый код] `backend/internal/service/study_service.go`:**
  - *Проблема:* Дублирующаяся проверка `utcOffsetMinutes` в `RecordActivity`; использование локального `time.Now()` вместо `.UTC()` в `UpdateGoals` и `GetStudyPlan`.
  - *Исправление:* Дубль удалён, время переведено в UTC.

### Модуль 4 — Backend AI, Email & S3 Storage
- **[Безопасность / Зависание воркеров] `backend/internal/ai/speechkit.go`, `audio_analysis.go`, `tts.go`:**
  - *Проблема:* Подпроцессы `ffmpeg`/`ffprobe` запускались без собственного таймаута (битый медиафайл мог навсегда занять воркер очереди); `speechkit.go` и `probeDuration` не задавали `-protocol_whitelist file,pipe` и не проверяли префикс `-`/`://` пути; `tts.go` не экранировал `'` в concat-списке и не ограничивал суммарный размер буфера в `synthesizeLiveChunk`.
  - *Исправление:* Добавлены валидация пути, `-protocol_whitelist file,pipe`, per-command таймауты (`15s` для `ffprobe`, `45s` для `ffmpeg`), экранирование кавычек в concat-файле и лимит 16 MiB на поток LiveTTS.
- **[Баг URL / Утечка соединений / Таймауты / TZ] `backend/internal/email/postbox.go`, `smtp.go`, `sender.go`:**
  - *Проблема:* `postbox.go` при наличии path-префикса в `Endpoint` дублировал префикс в `endpoint+path` и создавал новый `&http.Client{}` при каждом вызове, если `s.Client == nil`; `smtp.go` использовал `tls.DialWithDialer` (игнорируя `ctx`) и локальное `time.Now()` в заголовке `Date`; `ResendSender` падал по nil deref при `Client == nil` и не дренировал тело ответа.
  - *Исправление:* Исправлено построение `reqURL`, добавлен переиспользуемый `defaultPostboxHTTPClient`, `smtp.go` переведён на `tls.Dialer.DialContext` и `time.Now().UTC()`, `ResendSender` защищён от `nil` клиента с дренированием тела.
- **[Защита от OOM / Кодировка SigV4] `backend/internal/storage/blob/s3.go`:**
  - *Проблема:* `S3Store.Put` вызывал `io.ReadAll(r)` без лимита; `encodeSortedQuery` кодировал пробел как `+` вместо `%20` (нарушение AWS SigV4).
  - *Исправление:* Добавлен лимит `maxS3PutBytes = 50 MiB` (`io.LimitReader`) и замена `+` -> `%20` в канонической query-строке.

### Модуль 5 — Backend Persistence (PostgreSQL & Memory)
- **[Критический баг шкалы оценки + Full Table Scan] `backend/internal/repository/postgres/calibration.go`, `memory/calibration.go`:**
  - *Проблема:* `scoreToRubric05` ожидал шкалу `10..160`, тогда как продакшен-оценки в `evaluations.score` хранятся в диапазоне `0.0..1.0` — все реальные оценки попадали в рубрику `0`, искажая QWK/MAE/MeanBias/DriftAlert. Кроме того, `postgres/calibration.go` выгружал всю таблицу `calibration_reviews` без фильтрации по `evalIDs`.
  - *Исправление:* В обеих реализациях шкала `(0, 1]` автоматически масштабируется (`* 160`) при сохранении обратной совместимости со шкалой `10..160` (фикстуры/тесты). SQL-запрос ревью теперь фильтрует `WHERE cr.evaluation_id = ANY($1)` через `pq.Array(evalIDs)`.
- **[Управление соединениями БД] `backend/internal/repository/postgres/postgres.go`:**
  - *Исправление:* Добавлен `db.SetConnMaxIdleTime(2 * time.Minute)` для своевременного освобождения простаивающих соединений.

### Модуль 6 — Frontend Proxy, Directus Route & Service Worker
- **[OOM-защита при потоковой передаче] `src/app/directus/[...path]/route.ts`:**
  - *Проблема:* При chunked-ответе без `Content-Length` вызов `await response.arrayBuffer()` буферизовал весь ответ в память контейнера (768 MB) до проверки лимита `10 MB`.
  - *Исправление:* Реализовано инкрементальное чтение потока `readBoundedBody` с немедленной отменой (`reader.cancel()`) при превышении 10 MB.
- **[Производительность / Безопасность cookie / Dev CSP] `src/proxy.ts`:**
  - *Исправление:* Устранён повторный расчёт `cspForNonce(nonce)`, добавлен флаг `secure: process.env.NODE_ENV === 'production'` для `det_locale` и dev-исключения `connect-src` для локальной разработки.
- **[Кодировка UTF-8 в JWT / Кэширование SW] `src/lib/auth-session.ts`, `public/sw.js`:**
  - *Проблема:* `JSON.parse(atob(...))` падал/искажал данные при наличии кириллицы в claims JWT; `sw.js` мог кэшировать сам `/sw.js` по правилу `\.js$` и не ограничивал рост `STATIC_CACHE`/`PAGE_CACHE`.
  - *Исправление:* Декодирование JWT переведено на UTF-8 (`TextDecoder` по массиву байт); `/sw.js` исключён из перехвата; добавлена функция `trimCache` (120 статика / 40 страниц).

### Модуль 7 & 8 — Frontend Lib, Stores, Hooks & Components
- **[Гонка / Утечка MediaStream] `src/lib/useAudioRecorder.ts`:**
  - *Проблема:* Быстрый повторный вызов `startRecording()` до завершения `getUserMedia` мог оставить незакрытые треки микрофона, а `onstop` старого рекордера мог очистить треки нового.
  - *Исправление:* Введён счётчик поколений `recordingGenRef` для защиты `getUserMedia`, `ondataavailable` и `onstop`.
- **[Отмена запросов TTS] `src/lib/tts.ts`:**
  - *Исправление:* Добавлен `AbortController` для отмены in-flight запросов `/api/v1/tts` при смене или остановке озвучки.
- **[Необработанные исключения Storage] `src/store/useProgressStore.ts`, `useSettingsStore.ts`, `src/app/auth/callback/page.tsx`:**
  - *Проблема:* Прямые вызовы `localStorage.setItem` / `sessionStorage.getItem` без `try/catch` падали в приватном режиме Safari или при переполнении квоты; в `auth/callback` таймеры `setTimeout` не очищались при размонтировании.
  - *Исправление:* Все операции со storage обёрнуты в `safeStorageSet`/`try/catch`, таймеры в `auth/callback` очищаются в cleanup-эффекте.
- **[Defense-in-depth XSS / Утечка состояния] `src/components/institutions/InstitutionsMap.tsx`, `src/components/seo/JsonLd.tsx`:**
  - *Исправление:* В HTML попапа Leaflet экранируются `escapeHtml(safeExternalUrl(...))` и числовой `minScore`; добавлен флаг отмены `active` в `fetchData`; в `JsonLd.tsx` дополнительно экранируются `>`, `&`, `\u2028`, `\u2029`.
- **[Ошибка часового пояса в SM-2] `src/components/dashboard/SrsFlashcards.tsx`:**
  - *Проблема:* Смешение локального `setDate(...)` с UTC `toISOString().split('T')[0]` ломало расчёт streak и `dueDate` около полуночи в часовых поясах, отличных от UTC (например, UTC+3). Также использовалась смещённая сортировка `.sort(() => Math.random() - 0.5)`.
  - *Исправление:* Все календарные даты вычисляются единой функцией `localDateString`, перемешивание заменено на Fisher–Yates.
- **[Кодирование URL-параметров / Локальный WS] `src/lib/api.ts`, `src/app/arena/page.tsx`:**
  - *Исправление:* Все динамические сегменты пути в `ApiClient` обёрнуты в `encodeURIComponent`; в `arena/page.tsx` поддержан `127.0.0.1` наравне с `localhost`.

### Модуль 9 — Инфраструктура и Nginx
- **[Уязвимость экспозиции метрик] `nginx/det-academy.ru.modern.conf`:**
  - *Проблема:* Отсутствовал блок `location = /api/v1/metrics` с ограничением `127.0.0.1` / `::1`, из-за чего метрики проксировались наружу через `location /api/`; блок `directus.det-academy.ru` не включал `server_tokens off` и использовал `api_zone` вместо объявленной `directus_zone`.
  - *Исправление:* Добавлена изоляция `/api/v1/metrics`, включён `server_tokens off` и применён `directus_zone`.

---

## 2. Рекомендации на следующий этап (архитектурные / среднесрочные)

1. **Совместимость `S3Store` с `EvaluationQueue`:** при включении `MEDIA_STORAGE_BACKEND=s3` в `media_assets.file_path` записывается ключ S3, тогда как `SpeechKitTranscriber` и `ai.AnalyzeSpeech` ожидают локальный файл. Рекомендуется добавить скачивание во временный файл перед запуском `ffmpeg` с гарантированной очисткой.
2. **Дедупликация запросов БД в `StudyService.GetDashboard` и `CATService`:** `GetDashboard` вызывает `GetUserSessions` и `GetErrors` повторно внутри `GetStudyPlan`; в `CATService.CompleteSession` стоит предзагружать `GetAllAssignedQuestions` в map один раз вместо вызовов внутри цикла.
3. **Экранирование wildcard-символов `LIKE` в PostgreSQL (`%`, `_`, `\`):** в `postgres/postgres.go` (`ListAll`, `ListVocabulary`, `SearchInstitutions`) экранировать спецсимволы поиска, чтобы ввод `%` не приводил к лишнему сканированию.
4. **Пиннинг SSH host key в GitHub Actions (`.github/workflows/deploy.yml`, `backup.yml`):** заменить `ssh-keyscan` на заранее сохранённый секрет `DEPLOY_SSH_KNOWN_HOSTS` для защиты от MITM.
5. **Обязательный STARTTLS в `SMTPSender`:** при передаче учётных данных на порту 587 возвращать ошибку, если сервер не предлагает `STARTTLS` (защита от downgrade-атаки), с явным флагом `AllowInsecure` только для локальных тестов.
6. **Нормализация ошибок API в handler'ах:** заменить оставшиеся возвраты `err.Error()` в `auth_handler.go`, `study_handler.go`, `admin_handler.go` на контролируемые клиентские сообщения с логированием деталей только на сервере.
