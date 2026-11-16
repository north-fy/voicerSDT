# Voicer

Личный AI-ассистент для технических собеседований: слушает системный звук, показывает live-транскрипт и подсказывает ответ по горячей клавише.

> **Статус:** MVP-0, шаг 5 из 6 выполнен. Работают оверлей, трей, хоткеи, content protection, захват системного звука, live-транскрипт через Deepgram, ответ LLM по хоткею, сохранение контекста и пресетов, ключи в macOS Keychain.
>
> Платформа: macOS. Архитектура готова к будущему Windows-порту.
>
> Полный план: [PLAN.md](PLAN.md).

## Что уже работает

- Wails v3 + React/TypeScript, прозрачный frameless-оверлей: «пилюля» ↔ панель.
- Оверлей поверх всех окон и fullscreen-приложений (`NSPanel`, floating level, all Spaces).
- Content protection: окно исключено из захвата экрана (`NSWindowSharingNone`).
- Приложение живёт в menu bar, без иконки в Dock (`UIElement` + `ActivationPolicyAccessory`).
- Монохромная template-иконка в menu bar (корректно выглядит в светлой и тёмной теме).
- Глобальные хоткеи без разрешения Accessibility.
- Захват системного звука через отдельный Swift-хелпер на ScreenCaptureKit: 16 kHz, mono, s16le.
- Индикатор уровня в пилюле и шапке реагирует на реальный звук собеседника.
- Live-транскрипт Deepgram: interim-строка обновляется на лету, финальные реплики остаются в ленте.
- Устойчивость STT: keepalive, реконнект с backoff, понятные статусы подключения.
- Онбординг разрешения Screen Recording: статус в настройках, кнопки «Запросить доступ» и «Настройки macOS», понятная ошибка с повтором.
- Онбординг ключа Deepgram: ошибка `stt_key_missing` не останавливает захват звука.
- Ответ LLM по `⌘⇧A`: стриминг в оверлей, учёт темы, навыков, промпта и последних 12 реплик.
- Провайдеры: OpenAI-совместимый (OpenAI, OpenRouter, DeepSeek, vLLM), Anthropic, Gemini.
- Отмена ответа, повторный запрос, понятные ошибки ключа/авторизации без остановки транскрипта.
- Контекст (тема, навыки, промпт, язык, формат) сохраняется между запусками.
- Пресеты контекста: сохранение, переключение и удаление профилей под разные собеседования.
- Ключи Deepgram и LLM хранятся в macOS Keychain; переменные окружения остаются как fallback.
- Выбор LLM-провайдера, модели и base URL в настройках с сохранением в JSON.

## Чего ещё нет

- Стабильной подписи и universal-сборки (шаг 6).
- Скриншотов, истории, мок-интервью.

## Требования

- macOS 14+ (проверено на macOS 26.7.2).
- Go 1.26+ (установлен 1.27.3).
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`.
- Node.js + npm (установлен Node 26.13.1).
- Xcode Command Line Tools: нужны `swiftc` для аудио-хелпера и подпись `.app`.
- Ключ Deepgram для транскрипции.
- Ключ одного LLM-провайдера для ответов: OpenAI, Anthropic или Gemini.

## Сборка и запуск

```bash
export PATH="$HOME/go/bin:/opt/homebrew/bin:$PATH"

npm install --prefix frontend
wails3 build          # бинарник + bin/audiocap
wails3 package        # .app: bin/voicer.app (хелпер копируется внутрь)

# ключи добавляются в настройках приложения (macOS Keychain)
./scripts/run.sh      # или: task run:env
```

Ключи вводятся в настройках Voicer и хранятся в macOS Keychain, поэтому `.app` можно
запускать и через Finder. Для dev-режима остаётся `.env.local`: `scripts/run.sh` читает
файл и запускает упакованное приложение, `./scripts/run.sh dev` поднимает `wails3 dev`
с тем же окружением. Переменные окружения имеют приоритет над настройками для
`VOICER_LLM_*`, а для ключей приоритет обратный — Keychain важнее env.

Без ключа приложение всё равно запускается: звук захватывается и level meter работает,
но транскрипта не будет — UI покажет ошибку с подсказкой.

`wails3 build` и `wails3 package` сами собирают Swift-хелпер (`native/audiocap/build.sh`,
universal arm64 + x86_64). Отдельная сборка нужна только для отладки:

```bash
./native/audiocap/build.sh
./bin/audiocap --probe          # {"granted":true,...}
./bin/audiocap --list           # список дисплеев
AUDIOCAP_ARCHS=arm64 ./native/audiocap/build.sh   # быстрая сборка
```

Dev-режим с hot reload:

```bash
VOICER_AUTOSTART_LISTEN=1 ./scripts/run.sh dev
```

Выход — через меню в tray (иконка Voicer в menu bar) → «Выход». В dev-режиме можно
остановить процесс из терминала: хелпер завершится вместе с приложением.

## Разрешение Screen Recording

При первом запуске нажми «Слушать»: macOS покажет запрос на запись экрана и системного
звука. Если запрос не появился или доступ был отклонён:

1. Открой настройки из баннера ошибки или из Settings → «Настройки macOS».
2. System Settings → Privacy & Security → **Screen & System Audio Recording** → включи Voicer.
3. Перезапусти приложение: macOS применяет разрешение не сразу.

Важно: при ad-hoc подписи каждый пересобранный бинарник может выглядеть для TCC как новое
приложение, и macOS попросит разрешение снова. Это ожидаемо до перехода на стабильную
подпись (шаг 6).

## Ключ Deepgram

Транскрипция идёт через Deepgram streaming: модель `nova-3` (Deepgram сам подставляет
последний релиз `nova-3-general`) и язык `ru` по умолчанию. Ключ добавляется в
настройках Voicer → раздел «Deepgram» и хранится в macOS Keychain. Для dev-режима
поддерживается переменная `DEEPGRAM_API_KEY` (например, в `.env.local`, файл в
`.gitignore`):

```bash
./scripts/run.sh       # читает .env.local и запускает bin/voicer.app
task run:env           # то же через Taskfile
```

- Keychain важнее переменной окружения; в логе видно источник: `stt key source=keychain`.
- Без ключа захват звука работает, level meter реагирует, но UI покажет «Транскрипция недоступна».
- Неверный ключ даёт `stt_auth_failed` (HTTP 401); захват при этом не останавливается.
- Удалить ключ можно кнопкой «Удалить» в настройках; переменная окружения при этом снова станет источником, если задана.

Язык и модель можно переопределить без пересборки:

```bash
VOICER_STT_LANGUAGE=multi ./scripts/run.sh   # смешанная русская/английская речь
VOICER_STT_LANGUAGE=en VOICER_STT_MODEL=nova-2 ./scripts/run.sh
VOICER_STT_MODEL=nova-3-medical ./scripts/run.sh
VOICER_DEEPGRAM_URL=ws://127.0.0.1:8765/v1/listen ./scripts/run.sh  # fake/self-hosted endpoint
```

Про модели Nova: `nova-3` — актуальное поколение Deepgram (в каталоге аккаунта последняя
версия `nova-3-general` от 2026-10-16, модели Nova-4 нет). Nova-3 поддерживает русский
(`ru`, `ru-RU`, `ru-Latn`) нативно, поэтому отдельная старая `nova-2-general` для русского
не нужна. Когда Deepgram выпустит следующее поколение, достаточно передать его имя через
`VOICER_STT_MODEL` — код не привязан к конкретной модели.

## LLM

Ответ по `⌘⇧A` стримится от выбранного провайдера. Ключи добавляются в настройках
(Keychain); переменные окружения из `.env.local` тоже работают и удобны для dev:

| Провайдер | Ключ | База по умолчанию | Модель по умолчанию |
|---|---|---|---|
| `openai` | `OPENAI_API_KEY` | `https://api.openai.com/v1` | `gpt-4o-mini` |
| `anthropic` | `ANTHROPIC_API_KEY` | `https://api.anthropic.com` | `claude-3-5-haiku-latest` |
| `gemini` | `GEMINI_API_KEY` (или `GOOGLE_API_KEY`) | `https://generativelanguage.googleapis.com/v1beta` | `gemini-3.5-flash` |

Провайдер, модель и base URL выбираются в настройках и сохраняются в `settings.json`;
без явного выбора провайдер определяется автоматически по первому найденному ключу.
Env-переопределения `VOICER_LLM_PROVIDER` / `VOICER_LLM_MODEL` / `VOICER_LLM_BASE_URL`
имеют приоритет над настройками:

```bash
VOICER_LLM_PROVIDER=openai \
OPENAI_API_KEY=sk-... \
VOICER_LLM_MODEL=gpt-4o-mini \
./scripts/run.sh
```

OpenAI-совместимый адаптер работает с любым шлюзом (OpenRouter, DeepSeek, vLLM):

```bash
VOICER_LLM_PROVIDER=openai \
OPENAI_API_KEY=sk-... \
VOICER_LLM_BASE_URL=https://openrouter.ai/api/v1 \
VOICER_LLM_MODEL=anthropic/claude-sonnet-4.5 \
./scripts/run.sh
```

Поведение:

- модель получает system-промпт (тема, навыки, инструкции, язык `ru`, формат) и
  последние 12 реплик транскрипта; последняя реплика помечается как вопрос;
- `max_tokens=500`, температура `0.4`, ответ стримится в оверлей;
- `⌘⇧A` при пустом вводе берёт последний вопрос из транскрипта;
- без ключа LLM транскрипт и захват звука продолжают работать, UI показывает
  `llm_key_missing` с подсказкой;
- 401/403 дают `llm_auth_failed`, сетевые сбои — `llm_connect_failed`;
- у Gemini flash/lite отключён thinking, иначе короткий ответ обрезается лимитом
  `max_tokens`; внутренние reasoning-части не показываются;
- новый `⌘⇧A` отменяет предыдущий ответ.

Dev-хелперы для проверки без хоткея: `VOICER_AUTOSTART_ASK=<секунды>` и
`VOICER_AUTOSTART_QUESTION=<текст>`.

## Настройки и ключи

- Профиль и пресеты: `~/Library/Application Support/Voicer/settings.json`, права `0600`,
  атомарная запись. Каталог переопределяется `VOICER_CONFIG_DIR` (используется тестами).
- Ключи: macOS Keychain, service `dev.north.voicer`, accounts `deepgram`, `openai`,
  `anthropic`, `gemini`. Приложение обращается к Keychain через `/usr/bin/security`,
  поэтому ad-hoc пересборки не вызывают новых запросов доступа.
- Приоритет ключей: Keychain → переменная окружения. Приоритет LLM-настроек:
  env → `settings.json`.
- Пресет сохраняет тему, навыки, промпт, язык и формат; сохранение под тем же именем
  обновляет существующий пресет.
- Для тестов без Keychain: `VOICER_KEYCHAIN_DISABLED=1` (in-memory store).
- Проверить Keychain из терминала без вывода секрета:

```bash
/usr/bin/security find-generic-password -s dev.north.voicer -a deepgram >/dev/null && echo ok
```

## Хоткеи

| Хоткей | Действие |
|---|---|
| `⌘⇧A` | Ответить на последний вопрос через LLM |
| `⌘⇧L` | Старт/стоп захвата системного звука |
| `⌘⇧H` | Показать/скрыть оверлей |

## Проверки шагов 2–5

- Хелпер отдаёт ровный поток PCM: 32000 байт/сек (16 kHz × mono × 2 байта).
- `--probe`, `--list` и захват с тоном проверены вручную; пик сигнала совпадает с тоном.
- Интеграционный тест `internal/audio` поднимает реальный ScreenCaptureKit-хелпер:

```bash
# во время теста должен играть любой звук
VOICER_AUDIO_TEST=1 go test ./internal/audio -run TestSourceIntegration -v
```

- End-to-end через приложение: `VOICER_AUTOSTART_LISTEN=1` → в логе
  `audio flowing (16000 Hz, 1 channel, s16le)`; при выходе хелпер завершается без осиротевших процессов.
- STT-тесты не требуют сети: локальный `httptest` + Gorilla WebSocket проверяет
  partial/final, параметры запроса, отсутствие ключа, 401 и реконнект.

```bash
go test ./internal/... -race
```

- Без ключа: в логе `transcription disabled`, звук продолжает течь.
- С неверным ключом против реального Deepgram: `stt_auth_failed: HTTP 401`, захват не останавливается.
- Полный путь STT проверен на локальном fake-Deepgram:
  `DEEPGRAM_API_KEY=fake VOICER_DEEPGRAM_URL=ws://127.0.0.1:8765/v1/listen VOICER_AUTOSTART_LISTEN=1`.
- Живой тест с настоящим ключом (русская речь через `say -v Milena`, WAV 16 kHz mono):
  распознаётся «Привет. Это тест системы транскрипции Voicer.» и следующая фраза.

```bash
say -v Milena -o speech.aiff "Привет! Это тест системы транскрипции Voicer. Мы проверяем распознавание русской речи."
afconvert -f WAVE -d LEI16@16000 -c 1 speech.aiff speech.wav

VOICER_DEEPGRAM_LIVE=1 DEEPGRAM_API_KEY=... VOICER_STT_SAMPLE=./speech.wav \
  VOICER_STT_EXPECT="тест,транскрипц" go test ./internal/stt -run TestDeepgramLive -v
```

- E2E с настоящим ключом: `VOICER_AUTOSTART_LISTEN=1 ./scripts/run.sh` + `afplay speech.wav`
  → в логе `stt language="ru" model="nova-3"`, `stt connected` и русские реплики из системного звука.
- LLM проверен без реального ключа: локальный fake OpenAI SSE-сервер
  (`VOICER_LLM_BASE_URL=http://127.0.0.1:8787/v1`) получает prompt с транскриптом
  и возвращает стриминговый ответ; в логе `answer ready (197 chars)`.
- Без ключа LLM: `llm failed: llm_key_missing`, при этом захват и транскрипт работают.

```bash
go test ./internal/llm ./internal/prompt ./internal/services -race
```

- Тесты провайдеров поднимают `httptest` и проверяют SSE-разбор, заголовки авторизации,
  параметры запроса, 401 и ошибки внутри стрима.
- `wails3 build` и `wails3 package` проходят, `.app` подписан ad-hoc, хелпер лежит в
  `bin/voicer.app/Contents/MacOS/audiocap`.

Шаг 5 проверен на упакованном приложении:

- ключи Deepgram и Gemini добавлены в Keychain, env-переменные при запуске сняты:
  в логе `stt key source=keychain`, ответ Gemini получен без `.env.local`;
- сохранённый `settings.json` с пресетом загружается при старте:
  `settings loaded … (presets=1 provider="gemini")`, ручной вопрос отвечен сохранённой моделью;
- полный E2E: системный звук → Deepgram (`ru`, `nova-3`) → Gemini →
  `answer ready (140 chars)`;
- unit-тесты покрывают round-trip настроек, права `0600`, повреждённый JSON, пресеты,
  приоритет Keychain/env, сохранённый контекст и язык в `Ask`;
- Keychain round-trip тест: `VOICER_KEYCHAIN_TEST=1 go test ./internal/secrets -run TestKeychainRoundTrip -v`.

Проверить content protection вручную: расшарить экран в Zoom/Meet и убедиться, что
оверлей не виден. На некоторых методах захвата macOS поведение может отличаться —
это best-effort, см. раздел рисков в [PLAN.md](PLAN.md).

## Структура

```
voicer/
├── main.go                      # окно, трей, хоткеи, content protection
├── internal/
│   ├── audio/source.go          # PCM-контракт, level meter
│   ├── audio/source_darwin.go   # lifecycle Swift-хелпера, разрешение
│   ├── stt/stream.go            # интерфейс Transcriber, события, ошибки
│   ├── stt/deepgram.go          # Deepgram WebSocket, реконнект, keepalive
│   ├── llm/provider.go          # интерфейс Provider, Delta, коды ошибок
│   ├── llm/openai.go            # OpenAI-совместимый SSE
│   ├── llm/anthropic.go         # Anthropic Messages SSE
│   ├── llm/gemini.go            # Gemini generateContent SSE
│   ├── llm/factory.go           # выбор провайдера по env, дефолты
│   ├── prompt/builder.go        # system/user промпт из контекста и транскрипта
│   ├── settings/settings.go     # settings.json, дефолты, атомарная запись
│   ├── secrets/secrets.go       # Keychain через security CLI, memory-store для тестов
│   ├── services/app.go          # сессия, события, транскрипт, стриминг ответа
│   └── services/config.go       # настройки, пресеты, ключи для UI
├── native/audiocap/
│   ├── main.swift               # ScreenCaptureKit → s16le в stdout
│   └── build.sh                 # universal arm64 + x86_64
├── frontend/src/                # React-оверлей
├── frontend/bindings/           # сгенерированные Wails-биндинги
├── tools/trayicon/              # генератор menu bar иконки
├── build/                       # Info.plist, иконки, Taskfile
├── PLAN.md
└── README.md
```

## Протокол аудио-хелпера

- stdout — только PCM s16le, 16 kHz, mono.
- stderr — JSON-строки: `ready`, `format`, `error`, `stopped`.
- остановка — закрытие stdin (EOF); SIGTERM/SIGINT — резервный путь.
- коды выхода: `2` — нет разрешения, `3` — нет дисплея, `4` — сбой захвата, `5` — неверные аргументы.

## Следующий шаг

Шаг 6: universal-сборка, стабильная подпись (самоподписанный сертификат для TCC),
финальная документация и проверка на реальном звонке.
