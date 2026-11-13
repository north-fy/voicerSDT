# Voicer

Личный AI-ассистент для технических собеседований: слушает системный звук, показывает live-транскрипт и подсказывает ответ по горячей клавише.

> **Статус:** MVP-0, шаг 2 из 6 выполнен. Работают оверлей, трей, хоткеи, content protection и захват системного звука с индикатором уровня. Транскрипция и LLM — следующие шаги.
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
- Онбординг разрешения Screen Recording: статус в настройках, кнопки «Запросить доступ» и «Настройки macOS», понятная ошибка с повтором.
- Заглушка пайплайна ответа: `answer:start` → `answer:delta` → `answer:done`.
- Настройки контекста (тема, навыки, промпт) — пока локально в UI, без сохранения.

## Чего ещё нет

- Транскрипции (Deepgram).
- Реальных LLM-провайдеров.
- Сохранения настроек и ключей (Keychain).
- Скриншотов, истории, мок-интервью.

## Требования

- macOS 14+ (проверено на macOS 26.7.2).
- Go 1.26+ (установлен 1.27.3).
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`.
- Node.js + npm (установлен Node 26.13.1).
- Xcode Command Line Tools: нужны `swiftc` для аудио-хелпера и подпись `.app`.

## Сборка и запуск

```bash
export PATH="$HOME/go/bin:/opt/homebrew/bin:$PATH"

npm install --prefix frontend
wails3 build          # бинарник + bin/audiocap
wails3 package        # .app: bin/voicer.app (хелпер копируется внутрь)
open bin/voicer.app
```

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
VOICER_AUTOSTART_LISTEN=1 wails3 dev   # сразу стартует захват звука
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

## Хоткеи

| Хоткей | Действие |
|---|---|
| `⌘⇧A` | Ответить на последний вопрос (сейчас — заглушка) |
| `⌘⇧L` | Старт/стоп захвата системного звука |
| `⌘⇧H` | Показать/скрыть оверлей |

## Проверки шага 2

- Хелпер отдаёт ровный поток PCM: 32000 байт/сек (16 kHz × mono × 2 байта).
- `--probe`, `--list` и захват с тоном проверены вручную; пик сигнала совпадает с тоном.
- Интеграционный тест `internal/audio` поднимает реальный ScreenCaptureKit-хелпер:

```bash
# во время теста должен играть любой звук
VOICER_AUDIO_TEST=1 go test ./internal/audio -run TestSourceIntegration -v
```

- End-to-end через приложение: `VOICER_AUTOSTART_LISTEN=1` → в логе
  `audio flowing (16000 Hz, 1 channel, s16le)`; при выходе хелпер завершается без осиротевших процессов.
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
│   └── services/app.go          # состояние сессии, события, заглушка стриминга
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

Шаг 3: Deepgram streaming (`nova-3`, `language=multi`, `interim_results`) и live-транскрипт
в оверлее. Понадобится ключ Deepgram; он будет храниться в Keychain (шаг 5), пока — через env.
