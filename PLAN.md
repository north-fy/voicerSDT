# Voicer — план разработки

> Личный AI-ассистент для технических собеседований: слышит системный звук, показывает транскрипт и подсказывает ответ по горячей клавише.
>
> **Статус:** MVP-0, шаг 6 из 6 выполнен: universal-сборка, стабильная самоподписанная подпись, документация. Осталась ручная проверка на реальном звонке.
> **Дата:** 2026-11-16
> **Первый релиз:** macOS-first MVP-0. Кроссплатформенность (Windows) — следующий этап, архитектура готовится заранее.

---

## 1. Цель

Сделать самописный аналог sobes.tech Copilot без подписки и чужого бэкенда:

- приложение живёт в трее и не мешает в Dock;
- оверлей виден поверх звонка, но не попадает в шаринг экрана и скриншоты;
- системный звук собеседника превращается в live-транскрипт;
- по глобальному хоткею LLM стримит готовый к произнесению ответ с учётом темы, навыков и пользовательского промпта;
- ключи и настройки хранятся локально; аудио в MVP-0 нигде не сохраняется.

**Позиционирование и ответственность.** Инструмент личный, для подготовки и подстраховки. Запись разговора и использование ассистента на собеседовании могут нарушать правила компании и местное законодательство; ответственность за использование — на владельце.

---

## 2. Ключевые решения

| Область | Решение | Причина |
|---|---|---|
| Платформа MVP-0 | macOS 14+ (текущая машина: macOS 26.7.2) | Быстрый старт; Windows — следующим этапом |
| Desktop-фреймворк | **Wails v3.0.0** + React + TypeScript + Vite | Стабилен с 26.10.2026; из коробки content protection, глобальные хоткеи, трей, мультиокна |
| Go | 1.27.3 (требование Wails v3 — 1.26+) | Уже установлен |
| Захват системного звука (macOS) | Отдельный Swift-хелпер на ScreenCaptureKit → PCM в stdout | SCK из Go через cgo с блоками нестабилен; хелпер изолирован и тестируется отдельно |
| Формат аудио | 16 kHz, mono, signed 16-bit LE | Единый контракт для STT и будущего Windows-бэкенда |
| STT | Deepgram streaming (`nova-3`, multilingual) | Низкая задержка, endpointing, хороший ru/en |
| LLM | OpenAI-совместимый API (OpenAI / OpenRouter / DeepSeek), Anthropic, Gemini | Один UI — любые модели; ключ пользователя |
| Секреты | macOS Keychain через `/usr/bin/security` (позже Windows Credential Manager) | Не хранить ключи в JSON; ad-hoc пересборки не вызывают новых запросов доступа |
| Настройки | JSON в `os.UserConfigDir()` | Просто; SQLite появится вместе с историей |
| Хоткеи / трей | `app.GlobalShortcut`, встроенный трей Wails v3 | Carbon на macOS, `RegisterHotKey` на Windows — без своего cgo |
| Невидимость | `ContentProtectionEnabled` | `NSWindowSharingNone` на macOS, `WDA_EXCLUDEFROMCAPTURE` на Windows |
| История сессий | Нет в MVP-0 (в памяти) | Сначала проверить core-сценарий |
| Сборка | `.app` universal, self-signed сертификат | Нотаризация — позже |

Проверено на момент планирования:

- Wails v3.0.0 — stable (релиз 26.10.2026), требует Go 1.26+;
- `ContentProtectionEnabled` поддерживается на macOS и Windows (Win10 2004+);
- `app.GlobalShortcut` реализован через Carbon (macOS) и `RegisterHotKey` (Windows), Accessibility не требуется;
- `HiddenOnTaskbar`, `NativeWindow()`, `ExStyle`, несколько окон и трей — есть в v3.

---

## 3. Scope MVP-0

### Входит

1. Оверлей: свёрнутая «пилюля» и развёрнутая панель (транскрипт, ответ, кнопки).
2. Старт/стоп прослушивания, индикатор уровня, обработка ошибок.
3. Live-транскрипт ru/en с код-свитчингом; буфер последних 10–12 финальных реплик.
4. Глобальный хоткей «Ответить» → стриминг ответа LLM.
5. Окно контекста: тема, skills, custom prompt, язык ответа, стиль, провайдер/модель.
6. Пресеты контекста («Go Senior», «Frontend React», «HR-скрининг») как JSON-заготовки.
7. Ключи в Keychain, настройки в JSON, онбординг с разрешением Screen Recording.
8. Трей: Show/Hide, Start/Stop, Settings, Quit. Приложение без иконки в Dock (`LSUIElement`).
9. Сборка `.app` (universal), подпись, короткий README.

### Не входит в MVP-0

- скриншоты и vision-запросы;
- SQLite-история сессий;
- импорт резюме (PDF/DOCX) и вакансии;
- RAG по заметкам;
- мок-интервью и пост-анализ;
- TTS (озвучка ответа);
- System Design доска;
- трекер вакансий;
- автообновление и нотаризация;
- Windows/Linux (только архитектурные швы).

---

## 4. Пользовательские сценарии

### Первый запуск

1. Приложение появляется в трее, оверлей скрыт.
2. Онбординг: объяснение, зачем нужно Screen Recording, кнопка в System Settings.
3. Ввод ключа Deepgram и ключа LLM-провайдера (хранятся в Keychain).
4. Выбор/создание контекста: тема, skills, промпт.
5. Проверка: короткий тест захвата звука и тестовый ответ.

### Собеседование

1. Хоткей `Cmd+Shift+L` — старт прослушивания.
2. Транскрипт появляется в оверлее с задержкой ~1 с.
3. Хоткей `Cmd+Shift+A` — ответ на последний вопрос; ответ стримится.
4. Повторный хоткей или кнопка Cancel — отмена генерации.
5. `Cmd+Shift+H` — скрыть/показать оверлей.
6. Стоп прослушивания; аудио никуда не пишется.

### Настройка контекста

1. Открыть Settings из трея или оверлея.
2. Заполнить тему, добавить skills чипами, написать custom prompt.
3. Выбрать стиль ответа и язык.
4. Сохранить как пресет; переключаться между пресетами одним кликом.

---

## 5. Архитектура

```
Zoom / Meet / Teams (системный звук собеседника)
        │
        ▼
ScreenCaptureKit helper (Swift, отдельный процесс)
  capturesAudio, excludesCurrentProcessAudio,
  16 kHz mono s16le → stdout
        │
        ▼
internal/audio.Source (Go)
  чтение PCM, level meter, реконнект
        │
        ▼
internal/stt.Stream (Deepgram WebSocket)
  partial / final utterance
        │
        ├──► events: transcript:*  ──► overlay (React)
        │
   хоткей Cmd+Shift+A
        │
        ▼
internal/prompt.Build
  тема + skills + custom prompt + стиль + последние реплики
        │
        ▼
internal/llm.Provider (streaming)
  OpenAI-compatible | Anthropic | Gemini
        │
        ▼
events: answer:delta / answer:done ──► overlay
```

### Поток данных и состояния

```
idle ──Start──► listening ──Ask──► answering ──done/cancel──► listening
  ▲                  │                                        │
  └──────Stop────────┴────────────────────────────────────────┘
```

- `listening` — идёт захват и транскрипция; доступен Ask.
- `answering` — идёт стриминг; новый Ask отменяет предыдущий запрос.
- Ошибки STT/LLM не роняют сессию: событие `error` + автопереподключение STT.

---

## 6. Модули

| Модуль | Ответственность |
|---|---|
| `internal/audio` | Интерфейс `Source`, PCM-контракт, буфер, уровень сигнала, lifecycle хелпера |
| `internal/stt` | Интерфейс `Stream`, Deepgram WS, реконнект, таймауты |
| `internal/llm` | Интерфейс `Provider`, адаптеры провайдеров, SSE-стриминг, отмена |
| `internal/prompt` | Сборка system/user-промпта, бюджеты токенов, защита от галлюцинаций |
| `internal/settings` | JSON-схема настроек, пресеты, дефолты, атомарная запись |
| `internal/secrets` | `Store` для ключей: Keychain через `security`, memory-store для тестов |
| `internal/services` | Wails-сервисы: Session, Settings; события в UI |
| `native/audiocap` | Swift-хелпер SCK |
| `frontend` | Оверлей, настройки, общие компоненты; никакой платформенной логики |

---

## 7. Швы под будущую кроссплатформенность

| Правило | Как соблюдаем |
|---|---|
| Ядро не знает про macOS | cgo/AppKit только в `*_darwin.go`; Swift — отдельный процесс |
| Звук — единый контракт | 16 kHz, mono, s16le для любого бэкенда |
| Окно — через Wails API | `ContentProtectionEnabled`, `AlwaysOnTop`, `HiddenOnTaskbar`, `GlobalShortcut`, трей |
| Хоткеи в конфиге | `"CmdOrCtrl+Shift+A"` — Wails сам мапит Cmd/Ctrl |
| Пути только через ОС | `os.UserConfigDir()`, `os.UserCacheDir()` |
| Секреты через ОС | `internal/secrets.Store`: Keychain сейчас, Credential Manager потом |
| UI не знает платформу | только сервисы и события |
| Сборка раздельно | Taskfile/скрипты на darwin и windows; CI-матрица с заготовкой под windows |

Интерфейс, который прячет различия:

```go
// internal/audio/source.go
type Source interface {
    Start(ctx context.Context, onPCM func(pcm []byte, level float64)) error
    Stop()
    Devices() ([]Device, error)
}
```

Будущая реализация Windows: WASAPI loopback через `moutend/go-wca` (pure Go, без MinGW). Файл `source_windows.go` добавляется без изменений в STT/LLM/UI.

### План Windows-порта (P1)

- `source_windows.go`: WASAPI loopback, конвертация f32 → mono s16.
- `ContentProtectionEnabled` уже работает (`WDA_EXCLUDEFROMCAPTURE`).
- `HiddenOnTaskbar: true`, `Windows.ExStyle` при необходимости.
- `GlobalShortcut` уже работает через `RegisterHotKey`.
- Сборка: amd64, WebView2 runtime, позже NSIS/MSIX.
- Проверка на реальной Windows 11 или VM.

---

## 8. Планируемая структура

```
voicer/
├── main.go                      # application.New, окна, трей, GlobalShortcut
├── internal/
│   ├── services/
│   │   ├── app.go               # start/stop, Ask, state machine, события
│   │   └── config.go            # настройки, пресеты, ключи для UI
│   ├── audio/
│   │   ├── source.go            # интерфейс + PCM-контракт
│   │   └── source_darwin.go     # SCK-хелпер
│   ├── stt/
│   │   ├── stream.go
│   │   └── deepgram.go
│   ├── llm/
│   │   ├── provider.go
│   │   ├── openai.go            # OpenAI / OpenRouter / DeepSeek
│   │   ├── anthropic.go
│   │   └── gemini.go
│   ├── prompt/
│   │   └── builder.go
│   ├── settings/
│   │   └── settings.go          # settings.json, дефолты, атомарная запись
│   └── secrets/
│       └── secrets.go           # Keychain Store + memory-store
├── native/audiocap/
│   ├── main.swift
│   └── build.sh                 # universal: arm64 + x86_64, lipo
├── frontend/
│   └── src/                     # оверлей и настройки (App.tsx, styles.css)
├── build/                       # Info.plist (LSUIElement), иконки, подпись
├── PLAN.md
└── README.md
```

Примечание: структура актуализирована по итогам шагов 0–5.

---

## 9. Технические детали

### 9.1 Оверлей

Окно Wails v3:

```go
application.WebviewWindowOptions{
    Name:                     "overlay",
    Title:                    "Voicer",
    Width:                    420,
    Height:                   560,
    Frameless:                true,
    AlwaysOnTop:              true,
    ContentProtectionEnabled: true,
    BackgroundColour:         application.RGBA{A: 0},
    // ... прозрачность и скругления
}
```

Дополнительно:

- `LSUIElement = true` в `build/darwin/Info.plist` и `ActivationPolicyAccessory` — нет иконки в Dock;
- `Mac.WindowClass = MacWindowClassPanel`, `Mac.PanelPreferences.NonActivating = true` — окно не забирает фокус у звонка;
- `Mac.CollectionBehavior = CanJoinAllSpaces | FullScreenAuxiliary | Stationary | IgnoresCycle` — поверх fullscreen и на всех Spaces;
- перетаскивание окна за header через `--wails-draggable: drag`;
- `ContentProtectionEnabled: true` — окно исключено из захвата.

### 9.2 Захват звука (macOS)

Swift-хелпер:

- `SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)`;
- `SCStreamConfiguration`: `capturesAudio = true`, `excludesCurrentProcessAudio = true`, `sampleRate = 16000`, `channelCount = 1`;
- видео минимальное: 2×2, 1 fps;
- фильтр: основной дисплей, исключить своё приложение;
- `addStreamOutput(.audio)` → float32 → s16le → stdout;
- stderr — JSON-строки (`ready`, `format`, `error`, `stopped`); код выхода ≠ 0 → понятная ошибка в UI;
- штатная остановка — EOF на stdin, SIGTERM/SIGINT — резервный путь;
- Go находит хелпер рядом с исполняемым файлом (`Contents/MacOS/audiocap`), в dev — в `bin/audiocap`;
- PCM-контракт: 16 kHz, mono, s16le, чанки по 100 мс; Go считает RMS-уровень по шкале −60 dBFS.

Требует разрешения **Screen & System Audio Recording** (Screen Recording). При отказе — онбординг с deep link в System Settings. Подпись стабильная (самоподписанный сертификат), поэтому TCC не сбрасывается при пересборке; ad-hoc fallback может снова запросить доступ.

### 9.3 STT

Реализация: `internal/stt` (`Transcriber` + `Deepgram`), Deepgram WebSocket.

Подключение:

- `wss://api.deepgram.com/v1/listen`, заголовок `Authorization: Token <key>`;
- `encoding=linear16`, `sample_rate=16000`, `channels=1`;
- `model=nova-3`, `language=ru`, `interim_results=true`, `smart_format=true`;
- `endpointing=300`, `utterance_end_ms=1000`;
- KeepAlive раз в 8 секунд;
- переопределения без пересборки: `VOICER_STT_LANGUAGE` (например, `multi` для смешанной речи)
  и `VOICER_STT_MODEL` (`nova-3-general`, `nova-3-medical`, `nova-2` и т. п.).

Поведение:

- partial обновляет текущую реплику в UI (`transcript:partial`), final добавляет в буфер (`transcript:final`);
- буфер в сервисе: последние 50 финальных реплик + текущий interim;
- запись PCM не блокирует захват: очередь на 32 чанка (~3.2 с), при переполнении старые чанки отбрасываются;
- при обрыве — реконнект с экспоненциальным backoff (0.5 → 8 с); аудио, накопленное во время обрыва, сбрасывается;
- `UtteranceEnd` и прочие служебные сообщения игнорируются, не ломая разбор `Results`;
- ошибка авторизации при переподключении не ретраится: статус `unavailable`;
- `VOICER_DEEPGRAM_URL` переопределяет endpoint (self-hosted Deepgram и локальные тесты);
- без ключа сервис не запускает STT и присылает `stt_key_missing`, но захват звука продолжает работать;
- коды ошибок: `stt_key_missing`, `stt_auth_failed`, `stt_connect_failed`, `stt_stream_failed`.

Модели: `nova-3` — актуальное поколение в каталоге Deepgram (последняя версия
`nova-3-general` от 2026-10-16, Nova-4 отсутствует). Русский поддерживается нативно
(`ru`, `ru-RU`, `ru-Latn`), поэтому дефолт — `language=ru`, а не `multi`.

### 9.4 LLM

Единый интерфейс (реализовано):

```go
type Provider interface {
    Name() string
    Model() string
    Stream(ctx context.Context, req Request) (<-chan Delta, error)
}

type Delta struct {
    Text string
    Err  error
}
```

- OpenAI-совместимый адаптер (`internal/llm/openai.go`): настраиваемый `base_url`,
  ключ, модель; работает с OpenAI, OpenRouter, DeepSeek, vLLM; SSE.
- Anthropic (`internal/llm/anthropic.go`): `/v1/messages`, system отдельно,
  `anthropic-version: 2023-06-01`, события `content_block_delta` / `message_stop`.
- Gemini (`internal/llm/gemini.go`): REST `streamGenerateContent?alt=sse`,
  `system_instruction`, `x-goog-api-key`; без Go SDK, только `net/http`.
  Для flash/lite отключён thinking (`thinkingBudget: 0`), reasoning-части
  отфильтровываются; дефолтная модель — `gemini-3.5-flash`.
- Выбор провайдера (`internal/llm/factory.go`): `VOICER_LLM_PROVIDER` или
  автодетект по первому найденному ключу; `VOICER_LLM_MODEL` / `VOICER_LLM_BASE_URL`
  переопределяют модель и endpoint.
- Отмена через `context.CancelFunc`; новый `Ask` отменяет предыдущий стрим.
- Структурированные ошибки: `llm_key_missing`, `llm_auth_failed`, `llm_connect_failed`,
  `llm_stream_failed`, `llm_no_question`, `llm_not_configured`.
- Ответ по умолчанию: короткий, структурированный, от первого лица, готовый произнести.
  `max_tokens=500`, температура `0.4`, хвост транскрипта — 12 реплик.

### 9.5 Промпт

System-шаблон (реализован в `internal/prompt/builder.go`):

```
Ты — ассистент кандидата на техническом собеседовании.
Отвечай от первого лица, кратко и структурированно, готовыми к произнесению фразами.
Не выдумывай опыт, которого нет в профиле. Если данных не хватает — предложи честную
формулировку, а не вымышленный факт.
Не пересказывай вопрос, сразу отвечай по существу.

Тема: {topic}
Навыки: {skills}
Дополнительные инструкции: {customPrompt}
Язык ответа: {language}
Формат: {style}
```

User-сообщение — нумерованный хвост транскрипта (до 12 реплик) и явная инструкция
ответить на последнюю реплику как на вопрос. Пустые поля контекста заменяются
дефолтами: тема «техническое собеседование», язык `ru`, формат «кратко, структурированно,
готовыми к произнесению фразами».

Источник вопроса для `⌘⇧A`: явный текст из поля ввода → текущий interim → последняя
финальная реплика. Если ничего нет, UI получает `llm_no_question` и подсказку включить
«Слушать».

### 9.6 Настройки

Фактический формат (`~/Library/Application Support/Voicer/settings.json`, права `0600`,
атомарная запись; каталог переопределяется `VOICER_CONFIG_DIR`):

```json
{
  "version": 1,
  "context": {
    "topic": "Go backend, senior",
    "skills": "Go, PostgreSQL, Kubernetes, gRPC",
    "customPrompt": "Отвечай как практикующий инженер, без воды.",
    "language": "ru",
    "style": "short"
  },
  "presets": [
    {
      "id": "p123",
      "name": "Go backend",
      "context": {
        "topic": "Go backend, senior",
        "skills": "Go, PostgreSQL",
        "customPrompt": "",
        "language": "ru",
        "style": "short"
      }
    }
  ],
  "llm": {
    "provider": "gemini",
    "baseUrl": "",
    "model": "gemini-3.5-flash"
  }
}
```

Ключи в JSON **не хранятся**: macOS Keychain, service `dev.north.voicer`, accounts
`deepgram`, `openai`, `anthropic`, `gemini`. Чтение — Keychain → env; для LLM-настроек
env `VOICER_LLM_*` важнее JSON. STT-параметры (`nova-3`, `ru`) и хоткеи в MVP-0 не
персистятся: модель/язык переопределяются `VOICER_STT_*`.

### 9.7 События Go → UI

| Событие | Payload |
|---|---|
| `state` | `idle` / `listening` / `answering` |
| `transcript:partial` | `{text}` |
| `transcript:final` | `{text, ts}` |
| `stt:status` | `{state, message}` |
| `answer:delta` | `{text}` |
| `answer:done` | `{text, usage}` |
| `audio:level` | `0..1` |
| `error` | `{code, message}` |

---

## 10. Этапы и оценки

| Шаг | Содержание | Результат | Дни |
|---|---|---|---|
| 0 ✅ | `wails3 init`, репозиторий, CI-заготовка | Готово: Wails v3.0.0, React/TS, git, сборка и `.app` | 0.5 |
| 1 ✅ | Оверлей, трей, хоткеи, content protection, скрытие из Dock, fullscreen-поведение | Готово: окно 380×560, layer 3, sharing state 0, `UIElement` | 1 |
| 2 ✅ | Swift-хелпер, `audio.Source`, уровень, онбординг разрешения | Готово: PCM 16 kHz mono идёт в Go, level meter, баннер разрешения | 1.5 |
| 3 ✅ | Deepgram, транскрипт, буфер реплик, реконнект | Готово: live-транскрипт в оверлее, partial/final, реконнект, онбординг ключа | 1 |
| 4 ✅ | LLM-адаптеры, стриминг, prompt builder, отмена | Готово: OpenAI-совместимый/Anthropic/Gemini, контекстный промпт, стриминг по `⌘⇧A` | 1 |
| 5 ✅ | Окно контекста, пресеты, Keychain, персистентность | Готово: settings.json, пресеты, ключи в Keychain, выбор провайдера/модели | 1 |
| 6 ✅ | Сборка universal, подпись, README, проверка на звонке | Готово: universal `.app`, стабильный сертификат, чек-лист; ручной звонок остаётся | 0.5–1 |
| **Итого** | | | **~5–6 дней** |

Порядок неслучаен: шаги 1–2 проверяют главные риски (невидимость и звук) до написания остального.

Фактически шаги 0–3 выполнены 2026-11-14, шаг 4 — 2026-11-15, шаг 5 — 2026-11-16, шаг 6 — 2026-11-16. Проверено:

- `wails3 build` и `wails3 package` проходят, `.app` подписан ad-hoc;
- процесс зарегистрирован как `UIElement` — иконки в Dock нет;
- окно 380×560, `kCGWindowLayer = 3` (floating), `kCGWindowSharingState = 0`;
- глобальные хоткеи зарегистрированы без ошибок (Carbon, без Accessibility);
- collection behavior и NSPanel заданы штатными опциями Wails, cgo не понадобился;
- Swift-хелпер отдаёт PCM 16 kHz mono s16le (32000 байт/сек), пик сигнала совпадает с тестовым тоном;
- в приложении звук доходит до Go (`audio flowing` в логе), level meter получает `audio:level`;
- хелпер завершается по EOF stdin вместе с приложением, осиротевших процессов нет;
- ошибки разрешения приходят в UI структурированным событием `error` с кнопками онбординга;
- Deepgram streaming: partial/final события проходят через сервис, финальные реплики копятся в буфере (50);
- без ключа захват звука продолжает работать, UI получает `stt_key_missing`;
- неверный ключ против реального Deepgram даёт `stt_auth_failed` (HTTP 401), аудио не останавливается;
- локальный fake-Deepgram подтверждает весь путь WebSocket → partial/final → `transcript:final`;
- реконнект с backoff покрыт тестом на локальном сервере.

---

## 11. Критерии приёмки MVP-0

- [ ] Приложение стартует в трее, без иконки в Dock.
- [ ] Хоткеи работают, когда активно Zoom / Google Meet / Teams.
- [ ] Оверлей поверх fullscreen-звонка.
- [ ] Оверлей не виден в шаринге экрана и на скриншоте.
- [ ] Речь собеседника появляется в транскрипте ≤1.5 с.
- [ ] Хоткей «Ответить»: первый токен ≤1.5 с, ответ стримится, отменяется.
- [ ] Ответ учитывает тему, skills, custom prompt и последние реплики.
- [ ] Переключение языка ответа ru/en.
- [ ] Настройки и ключи переживают перезапуск.
- [ ] При отсутствии ключа, разрешения или сети — понятная ошибка, а не тихий отказ.
- [ ] `.app` запускается на чистой macOS 14+ (тест на macOS 26.7.2).

### Ручная матрица проверки

| Сценарий | Ожидание |
|---|---|
| Zoom, шаринг экрана | оверлей отсутствует в шаринге |
| Google Meet в Chrome | оверлей отсутствует |
| Google Meet в Safari | проверить отдельно, возможны отличия |
| Teams | оверлей отсутствует |
| Fullscreen-звонок | оверлей поверх |
| Штатный скриншот `Cmd+Shift+3` | оверлея нет |
| Переключение аудиовыхода | звук продолжает захватываться или понятная ошибка |
| Нет разрешения Screen Recording | онбординг и deep link |
| Нет сети / неверный ключ | ошибка + повтор |

---

## 12. Упаковка и подпись

- `wails3 build` → бинарник; `wails3 package` → `.app` текущей архитектуры.
- `wails3 task package:universal` → universal `.app` (arm64 + x86_64); сборка вариантов
  идёт последовательно, чтобы не было гонки за `frontend/dist` и `bin/audiocap`.
- Swift-хелпер собирается под обе архитектуры и кладётся в `Contents/MacOS/`; подписывается
  **до** подписи приложения.
- `scripts/signing/setup.sh` создаёт самоподписанный сертификат `Voicer Self-Signed` в
  отдельном keychain `~/Library/Keychains/voicer-signing.keychain-db`, добавляет его в
  user search list и trust для code signing. Пароль keychain — случайный, `0600`, вне репозитория.
- `scripts/signing/sign.sh` подписывает хелпер и `.app`; без сертификата откатывается на ad-hoc.
- Нотаризация и DMG — после MVP-0.
- README: требования, установка, выдача разрешений, где взять ключи.

---

## 13. Риски

| Риск | Вероятность | Митигация |
|---|---|---|
| Wails v3 свежий, возможны баги | средняя | Пин версии; не обновляться вслепую; держать v2-план как fallback |
| Оверлей виден при некоторых методах захвата | средняя | Content protection + ручная матрица; фолбэк — скрывать окно на время шаринга |
| macOS 26 ужесточает TCC (периодические напоминания) | средняя | Стабильная подпись; позже перейти на Core Audio taps (macOS 14.4+), чтобы не просить Screen Recording только ради звука |
| Хелпер не получает разрешение | средняя | Хелпер внутри bundle, подпись тем же сертификатом, онбординг |
| Задержка STT/LLM выше ожиданий | средняя | Deepgram endpointing, таймауты, быстрый fallback на другую модель/провайдера |
| Конфликт глобальных хоткеев | низкая | Проверять ошибку регистрации, давать переназначение |
| Стоимость STT/LLM | низкая | Короткие ответы, лимиты, отображение расхода токенов позже |
| Юридические ограничения | — | Личное использование, аудио не сохраняется, ответственность пользователя |

---

## 14. Что нужно от владельца

- ключ **Deepgram** для STT;
- ключ хотя бы одного LLM-провайдера (удобнее всего OpenRouter — один ключ на GPT/Claude/Gemini);
- разрешение **Screen Recording** для приложения;
- самоподписанный сертификат создаётся скриптом `scripts/signing/setup.sh`; пароль
  login-keychain не нужен;
- проверка на реальном звонке (Zoom/Meet) — без этого нельзя подтвердить невидимость;
  чек-лист в README, автоматическая проверка `./scripts/check-overlay.sh` подтверждает
  `layer=3` и `sharing=0`.

Пока ключей нет, разработка идёт на мок-STT/мок-LLM: пайплайн и UI тестируются полностью, реальные адаптеры подключаются в конце.

---

## 15. Roadmap после MVP-0

| Приоритет | Этап | Содержание |
|---|---|---|
| P1 | Windows-порт | `source_windows.go` (WASAPI loopback, pure Go), сборка, тесты на Win11 |
| P1 | Скриншоты + vision | Весь экран / область, сжатие, vision-модели, исключение оверлея |
| P2 | История и контекст | SQLite, сессии, импорт резюме PDF/DOCX, вакансия, шаблоны ответов |
| P2 | Улучшение STT | Core Audio taps на macOS, локальный Whisper как альтернатива |
| P3 | Мок-интервью | AI-интервьюер, голосовой ввод, фидбек, разбор |
| P3 | TTS | Озвучка ответа в наушники |
| P3 | RAG и заметки | Поиск по личным материалам |
| P3 | Трекер вакансий | Канбан, конверсия, автоотклики |

---

## 16. Открытые вопросы

1. Точное имя бренда и bundle ID (`dev.north.voicer` как placeholder).
2. Нужен ли mic-capture (свои ответы) для более полного транскрипта — в MVP-0 нет.
3. Формат ответа по умолчанию: «коротко, тезисами» или «как рассказал бы вслух».
4. Нужен ли автозапуск при логине (LaunchAgent) в MVP-0 или позже.
5. Когда добавлять Windows: сразу после MVP-0 или после скриншотов.

---

## 17. Журнал решений

| Дата | Решение |
|---|---|
| 2026-11-14 | Взят Wails v3.0.0 вместо v2: content protection, глобальные хоткеи, трей и мультиокна из коробки |
| 2026-11-14 | macOS-first MVP-0; Windows отложен, но архитектура с `audio.Source` и platform-файлами готова к порту |
| 2026-11-14 | MVP-0 = транскрипция + ответ по хоткею + контекст (тема/skills/prompt); без скриншотов и истории |
| 2026-11-14 | STT — Deepgram streaming; LLM — OpenAI-совместимый + Anthropic + Gemini |
| 2026-11-14 | Аудио в MVP-0 не сохраняется на диск |

---

## 18. Журнал прогресса

### 2026-11-14 — шаги 0–1

Сделано:

- установлены `wails3 v3.0.0` и Node.js 26.13.1 (через Homebrew);
- создан проект `voicer` (React + TypeScript + Vite), Go-модуль `github.com/north/voicer`;
- реализован оверлей: прозрачный frameless NSPanel, 380×560, floating level, все Spaces + fullscreen auxiliary, non-activating;
- включён `ContentProtectionEnabled`; внешняя проверка `kCGWindowSharingState = 0`;
- приложение скрыто из Dock (`UIElement` + `ActivationPolicyAccessory`), добавлен tray с меню и монохромной template-иконкой;
- зарегистрированы хоткеи `⌘⇧A`, `⌘⇧L`, `⌘⇧H`;
- собран React-интерфейс: пилюля, панель, транскрипт-заглушка, стриминг ответа-заглушки, экран контекста;
- `wails3 build` и `wails3 package` проходят; `.app` подписан ad-hoc.

Замечания:

- `wails3 task common:update:build-assets` перезаписывает `Info.plist`: после запуска нужно
  вернуть `LSUIElement = true` и `LSMinimumSystemVersion = 14.0.0`;
- эмуляция хоткеев через `osascript` недоступна без Accessibility, поэтому проверка
  ограничена отсутствием ошибок регистрации;
- скриншот UI автоматически снять нельзя: у терминала нет разрешения Screen Recording,
  а сам оверлей исключён из захвата.

Следующий шаг: Swift-хелпер ScreenCaptureKit и `internal/audio.Source` (шаг 2).

### 2026-11-14 — шаг 2

Сделано:

- `native/audiocap/main.swift`: ScreenCaptureKit-хелпер, `capturesAudio`, `excludesCurrentProcessAudio`,
  видео 2×2 @1 fps, аудио 16 kHz mono, конвертация float32/int16/int32 → s16le с дизайном под моно;
- протокол хелпера: PCM в stdout, JSON-события в stderr, флаг `--list`, `--probe`,
  `--request-permission`, `--seconds` для отладки; остановка по EOF stdin;
- `native/audiocap/build.sh`: universal-сборка arm64 + x86_64, ad-hoc подпись;
- `internal/audio`: контракт `Source`, PCM-константы, RMS-уровень по шкале −60 dBFS,
  реализация `source_darwin.go` с lifecycle хелпера, чтением чанков 100 мс и структурированными ошибками;
- `internal/services`: `StartListening`/`StopListening`, события `audio:level` и `error`,
  сглаживание уровня, `LastError()` для UI, проверка и запрос разрешения, deep link в настройки;
- Taskfile собирает хелпер и кладёт его в `.app/Contents/MacOS/audiocap`;
- UI: реальный level meter, баннер ошибки с онбордингом разрешения, карточка статуса
  Screen Recording в настройках, обновлённые состояния кнопки «Слушать»;
- интеграционный тест `internal/audio` поднимает настоящий хелпер и проверяет поток, уровень и устройства.

Проверено:

- поток 32000 байт/сек, пик сигнала совпадает с тестовым тоном;
- `VOICER_AUTOSTART_LISTEN=1` + `wails3 package`: в логе `audio flowing (16000 Hz, 1 channel, s16le)`;
- при завершении приложения хелпер останавливается по EOF, осиротевших процессов нет;
- `go test ./internal/audio`, `go vet ./...`, `tsc` и `wails3 package` проходят.

Замечания:

- TCC привязывает разрешение к подписи: после пересборки ad-hoc бинарника macOS может
  запросить Screen Recording заново;
- SCK отдаёт системный микс (звук собеседника и всё остальное), микрофон не захватывается;
- уровень считается в Go, а не в Swift, чтобы хелпер оставался тонким.

Следующий шаг: Deepgram streaming и live-транскрипт (шаг 3).

### 2026-11-14 — шаг 3

Сделано:

- `internal/stt`: интерфейс `Transcriber`, события `Event`, статусы подключения и структурированные ошибки;
- `internal/stt/deepgram.go`: WebSocket-клиент Deepgram (`nova-3`, `language=multi`, interim results, endpointing),
  keepalive, неблокирующая очередь PCM с отбрасыванием старых чанков, реконнект с backoff,
  разбор `Results`/`Error`/`Metadata`, опция `WithEndpoint` для self-hosted и тестов;
- `internal/services`: транскрипция запускается вместе с захватом, финальные реплики копятся
  в буфере (50), события `transcript:partial`, `transcript:final`, `stt:status`;
  без ключа и при ошибке авторизации захват звука продолжает работать;
- UI: live-транскрипт с отдельным стилем interim, бейдж состояния Deepgram в футере,
  онбординг ключа в баннере ошибки и карточка Deepgram в настройках;
- тесты: локальный `httptest` + Gorilla WebSocket проверяет partial/final, параметры запроса,
  отсутствие ключа, HTTP 401 и реконнект; сервисные тесты покрывают буфер и жизненный цикл;
- dev-переменные: `VOICER_DEEPGRAM_URL` для fake-сервера, `DEEPGRAM_API_KEY` для ключа.

Проверено:

- `go test ./internal/... -race` проходит;
- без ключа: `transcription disabled`, при этом `audio flowing` и level meter работают;
- реальный Deepgram с неверным ключом: `stt_auth_failed: HTTP 401`, захват не останавливается;
- локальный fake-Deepgram: `stt connected` → partial/final → `voicer: transcript: расскажи про горутины`;
- живой тест с настоящим ключом (`TestDeepgramLive`, речь из `say`): 5 partial + final
  «Hello. This is a test of the Voicer transcription system.»;
- E2E через упакованное приложение с настоящим ключом: системный звук (`afplay` речи) →
  `stt connected` → три финальные реплики в логе, без ошибок парсинга;
- `UtteranceEnd` (в `channel` массив индексов) больше не ломает разбор сообщений — покрыто тестом;
- `tsc`, `wails3 package` и ad-hoc подпись проходят.

Замечания:

- ключ Deepgram проверен вручную; для dev он лежит в `.env.local` (gitignored), а в обычном
  режиме ключ хранится в macOS Keychain и задаётся в настройках приложения;
- Deepgram тарифицируется по секундам аудио; при простое захват всё равно отправляет тишину,
  пока включён режим «Слушать».

Следующий шаг: LLM-провайдеры и ответ по хоткею с учётом контекста (шаг 4).

### 2026-11-15 — русский режим STT

Сделано:

- `language=ru` по умолчанию в `internal/stt/deepgram.go` (было `multi`);
- опции `WithLanguage` / `WithModel` и env-переопределения `VOICER_STT_LANGUAGE`,
  `VOICER_STT_MODEL` — язык и модель меняются без пересборки;
- при старте STT в лог пишется фактическая пара `language=… model=…`;
- живой тест `TestDeepgramLive` параметризован языком и ожидаемой подстрокой
  (`VOICER_STT_LANGUAGE`, `VOICER_STT_EXPECT`).

Проверено:

- `go test ./internal/... -race` проходит, тест параметров запроса ждёт `language=ru`;
- живой Deepgram с русским сэмплом (`say -v Milena`):
  «Привет. Это тест системы транскрипции Voicer.»;
- E2E через `.app` с системным звуком: `stt language="ru" model="nova-3"` и две русские
  реплики в логе;
- каталог моделей аккаунта: Nova-3 актуален (версия `nova-3-general` 2026-10-16),
  Nova-4 нет, русский в Nova-3 поддерживается.

### 2026-11-15 — шаг 4

Сделано:

- `internal/llm`: интерфейс `Provider` (`Name`, `Model`, `Stream`), `Delta`, SSE-парсер,
  структурированные ошибки (`llm_key_missing`, `llm_auth_failed`, `llm_connect_failed`,
  `llm_stream_failed`, `llm_no_question`, `llm_not_configured`);
- адаптеры: OpenAI-совместимый (`/chat/completions`), Anthropic (`/v1/messages`),
  Gemini (`streamGenerateContent?alt=sse`); все на `net/http` без SDK;
- `factory.go`: `VOICER_LLM_PROVIDER` или автодетект по ключу, модель и base URL
  переопределяются через `VOICER_LLM_MODEL` / `VOICER_LLM_BASE_URL`;
- `internal/prompt`: system-промпт с темой, навыками, инструкциями, языком и форматом,
  user-сообщение с нумерованным хвостом транскрипта;
- `internal/services`: `Ask(AskInput)` собирает контекст (явный вопрос → interim →
  последняя реплика), строит промпт, стримит `answer:start` → `answer:delta` → `answer:done`,
  отменяет устаревший стрим, ошибки LLM не останавливают захват; `LLMStatus()` для UI;
- `main.go`: хоткей и трей вызывают `Ask`; dev-хелперы `VOICER_AUTOSTART_ASK` и
  `VOICER_AUTOSTART_QUESTION`;
- UI: контекст передаётся в `Ask`, финальный текст берётся из `answer:done`,
  карточка LLM в настройках, отдельные заголовки/подсказки для `llm_*` ошибок;
- тесты: SSE-разбор и заголовки всех трёх провайдеров, 401 и ошибки внутри стрима,
  фабрика/автодетект, prompt builder, сервис (нет ключа, нет вопроса, стриминг
  через fake-провайдер, interim как вопрос).

Проверено:

- `go test ./... -race` проходит;
- `tsc`/`vite build`, `wails3 package`, `codesign --verify --deep --strict` проходят;
- E2E: реальный Deepgram-транскрипт русской речи → prompt с контекстом у локального
  fake OpenAI SSE-сервера → `answer ready (197 chars)` в логе;
- без ключа LLM: `llm failed: llm_key_missing`, захват и транскрипт продолжают работать.

Замечания:

- реального ключа LLM в окружении нет, живой провайдер не проверялся; проверка шла
  против локального OpenAI-совместимого сервера;
- ключ добавляется в `.env.local` (`OPENAI_API_KEY` / `ANTHROPIC_API_KEY` / `GEMINI_API_KEY`)
  или в Keychain через настройки приложения (шаг 5).

Следующий шаг: сохранение контекста и пресетов, ключи в Keychain (шаг 5).

### 2026-11-16 — живая проверка Gemini

Сделано:

- получен рабочий ключ Gemini, провайдер проверен против реального API;
- `gemini-2.0-flash` больше недоступен новым ключам, дефолт заменён на `gemini-3.5-flash`;
- у flash/lite отключён thinking (`thinkingConfig.thinkingBudget = 0`): без этого
  Gemini 3.x тратит почти весь `max_tokens` на скрытые рассуждения и обрезает ответ
  (`finishReason: MAX_TOKENS`, пустой `content`);
- reasoning-части (`thought: true`) отфильтровываются и не попадают в UI;
- ключ добавлен в `.env.local` (gitignored), в трекаемые файлы не попадает.

Проверено:

- прямой запрос к API: валидный ответ «Горутина — это легковесный поток исполнения…»;
- упакованное приложение: `answer ready (188 chars)` по ручному вопросу;
- полный E2E: системный звук → Deepgram (`ru`, `nova-3`) → Gemini →
  `answer ready (193 chars)`;
- `go test ./internal/llm -race` покрывает thinking-конфиг и фильтрацию reasoning-частей.

Замечания:

- бесплатный тариф Gemini периодически отвечает `429 RESOURCE_EXHAUSTED`; приложение
  показывает это как `llm_stream_failed`, захват и транскрипт продолжают работать;
- если ключ был передан в чате/логах, его стоит перевыпустить.

### 2026-11-16 — шаг 5

Сделано:

- `internal/settings`: JSON-документ (`version`, `context`, `presets`, `llm`), дефолты,
  нормализация языка/формата, атомарная запись через временный файл с правами `0600`,
  путь `~/Library/Application Support/Voicer/settings.json` (`VOICER_CONFIG_DIR` для тестов);
- `internal/secrets`: интерфейс `Store`, Keychain через `/usr/bin/security`
  (service `dev.north.voicer`, accounts `deepgram`/`openai`/`anthropic`/`gemini`),
  in-memory store для тестов (`VOICER_KEYCHAIN_DISABLED=1`); выбран CLI, а не cgo,
  чтобы ad-hoc пересборки не вызывали новых запросов доступа;
- `internal/services/config.go`: `Settings`, `SaveSettings`, `SavePreset`, `DeletePreset`,
  `SetKey`, `DeleteKey`, `KeysStatus`; валидация провайдера, обновление пресета по имени;
- `Ask` использует сохранённые контекст, язык и формат; `LLMStatus` и `Ask` ходят за
  ключами через Keychain с fallback на env; явные `VOICER_LLM_*` по-прежнему важнее JSON;
- UI: сохранение профиля, выбор языка/формата, пресеты (сохранить/переключить/удалить),
  выбор провайдера/модели/base URL, управление ключами Deepgram и LLM, индикаторы источника;
- тесты: settings round-trip/права/повреждённый JSON, memory/Keychain store
  (`VOICER_KEYCHAIN_TEST=1`), персистентность через перезапуск сервиса, пресеты,
  приоритет Keychain над env, сохранённый контекст и язык в `Ask`;
- `.gitignore`: шаблон `secrets/` сужен до `/secrets/`, иначе новый `internal/secrets`
  не попадал бы в git.

Проверено:

- `gofmt -l main.go internal` — пусто; `go test ./... -race` проходит;
- `npm run build` (`tsc` + `vite`), `wails3 package`,
  `codesign --verify --deep --strict bin/voicer.app` проходят;
- ключи Deepgram и Gemini добавлены в Keychain, приложение запущено без env-ключей:
  `stt key source=keychain`, полный E2E системный звук → Deepgram → Gemini →
  `answer ready (140 chars)`;
- сохранённый `settings.json` с пресетом загружается при старте
  (`presets=1 provider="gemini"`), ручной вопрос отвечен сохранённой моделью
  (`answer ready (233 chars)`).

Следующий шаг: universal-сборка, стабильная подпись и проверка на реальном звонке (шаг 6).

### 2026-11-16 — шаг 6

Сделано:

- `Taskfile.yml`: задачи `build:universal` и `package:universal`;
  `wails3 task package:universal` собирает arm64 и amd64 последовательно, затем `lipo`;
- `build/darwin/Taskfile.yml`: universal-сборка без параллельной гонки за `frontend/dist`
  и `bin/audiocap`; macOS deployment target поднят до 14.0 (совпадает с `Info.plist`);
  бандл подписывается через `codesign:macos`;
- `scripts/signing/setup.sh`: одноразовое создание самоподписанного сертификата
  `Voicer Self-Signed` в отдельном keychain, trust для code signing, user search list,
  случайный пароль в `~/Library/Keychains/voicer-signing.password` (`0600`);
- `scripts/signing/sign.sh`: stable-подпись хелпера и `.app`, fallback на ad-hoc;
  переопределения `VOICER_SIGN_IDENTITY`, `VOICER_SIGN_KEYCHAIN`, `VOICER_SIGN_PASSWORD_FILE`;
- `scripts/window-info.swift` и `scripts/check-overlay.sh`: проверка запущенного оверлея
  (`layer=3`, `sharing=0`, ширина 380); задача `wails3 task check:overlay`;
- README: universal-сборка, подпись/TCC, автоматическая проверка и ручной чек-лист звонка;
- `.github/workflows/ci.yml`: Go checks (gofmt/golangci-lint/vet/test с `-race`) и frontend build на
  Ubuntu, universal macOS package с проверкой `lipo`/`codesign` и выгрузкой артефакта;
- `.golangci.yml`: конфиг golangci-lint v2 (standard linters, исключён `build/`),
  версия закреплена `v2.15.0` в CI;
- `.gitignore`: добавлены `*.p12` как страховка от случайного коммита ключевых файлов.

Проверено:

- `wails3 task package:universal` проходит; `lipo -archs` для приложения и хелпера —
  `x86_64 arm64`;
- `codesign --verify --deep --strict bin/voicer.app` проходит;
- designated requirement стабилен между двумя пересборками:
  `identifier "dev.north.voicer" and certificate leaf = H"…"`;
- universal `.app` запускается, Keychain-ключи читаются, Deepgram получает системный звук
  (`audio flowing`, `stt connected`, русские реплики);
- `./scripts/check-overlay.sh`: `owner=Voicer layer=3 sharing=0 bounds={ Width = 380; Height = 560 }`;
- после пересборки с сертификатом TCC-разрешение не сбрасывается;
- `golangci-lint run ./...` (v2.15.0, конфиг `.golangci.yml`) — `0 issues`;
  `actionlint` для workflow — без ошибок.

Осталось:

- ручной звонок в Zoom/Meet/Teams по чек-листу README: оверлей не должен попадать в
  шаринг экрана и превью собеседника; проверить `⌘⇧A`, `⌘⇧L`, `⌘⇧H` во время звонка;
- нотаризация Apple и DMG — вне MVP-0.
