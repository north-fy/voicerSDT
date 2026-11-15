# Voicer

Личный AI-ассистент для технических собеседований: слушает системный звук, показывает live-транскрипт и подсказывает ответ по горячей клавише.

> **Статус:** MVP-0, шаг 3 из 6 выполнен. Работают оверлей, трей, хоткеи, content protection, захват системного звука и live-транскрипт через Deepgram. LLM и сохранение настроек — следующие шаги.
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
- Заглушка пайплайна ответа: `answer:start` → `answer:delta` → `answer:done`.
- Настройки контекста (тема, навыки, промпт) — пока локально в UI, без сохранения.

## Чего ещё нет

- Реальных LLM-провайдеров.
- Сохранения настроек и ключей (Keychain).
- Скриншотов, истории, мок-интервью.

## Требования

- macOS 14+ (проверено на macOS 26.7.2).
- Go 1.26+ (установлен 1.27.3).
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`.
- Node.js + npm (установлен Node 26.13.1).
- Xcode Command Line Tools: нужны `swiftc` для аудио-хелпера и подпись `.app`.
- Ключ Deepgram для транскрипции.

## Сборка и запуск

```bash
export PATH="$HOME/go/bin:/opt/homebrew/bin:$PATH"

npm install --prefix frontend
wails3 build          # бинарник + bin/audiocap
wails3 package        # .app: bin/voicer.app (хелпер копируется внутрь)

# ключ Deepgram хранится в .env.local (gitignored), скрипт подхватывает его
./scripts/run.sh      # или: task run:env
```

`.env.local` уже содержит `DEEPGRAM_API_KEY`; формат — обычные `KEY=value` строки.
Скрипт `scripts/run.sh` читает файл и запускает упакованное приложение; `./scripts/run.sh dev`
поднимает `wails3 dev` с тем же окружением. Запуск `.app` через Finder переменные не наследует,
поэтому для STT используй скрипт (Keychain появится на шаге 5).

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
последний релиз `nova-3-general`) и язык `ru` по умолчанию. Ключ читается из
переменной `DEEPGRAM_API_KEY`; локально она лежит в `.env.local` (файл в `.gitignore`,
в репозиторий не попадает):

```bash
./scripts/run.sh       # читает .env.local и запускает bin/voicer.app
task run:env           # то же через Taskfile
```

- Запуск `.app` через Finder не наследует переменные оболочки — используй скрипт.
- `scripts/run.sh dev` запускает `wails3 dev` с ключом из `.env.local`.
- Без ключа захват звука работает, level meter реагирует, но UI покажет «Транскрипция недоступна».
- Неверный ключ даёт `stt_auth_failed` (HTTP 401); захват при этом не останавливается.
- `.env.local` — временное решение: хранение ключа в Keychain появится на шаге 5.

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

## Хоткеи

| Хоткей | Действие |
|---|---|
| `⌘⇧A` | Ответить на последний вопрос (сейчас — заглушка) |
| `⌘⇧L` | Старт/стоп захвата системного звука |
| `⌘⇧H` | Показать/скрыть оверлей |

## Проверки шагов 2–3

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
- `wails3 build` и `wails3 package` проходят, `.app` подписан ad-hoc, хелпер лежит в
  `bin/voicer.app/Contents/MacOS/audiocap`.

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
│   └── services/app.go          # сессия, события, буфер транскрипта, заглушка LLM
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

Шаг 4: LLM-провайдеры (OpenAI-совместимый, Anthropic, Gemini) и ответ по `⌘⇧A`
с учётом темы, навыков, промпта и последних реплик из буфера транскрипта.
