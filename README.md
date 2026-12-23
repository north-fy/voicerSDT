# Voicer

[![CI](https://github.com/north-fy/voicerSDT/actions/workflows/ci.yml/badge.svg?branch=dev)](https://github.com/north-fy/voicerSDT/actions/workflows/ci.yml)

Личный AI-ассистент для технических собеседований: слушает системный звук, показывает live-транскрипт и подсказывает ответ по горячей клавише.

> **Статус:** MVP-0, шаг 6 из 6 выполнен: universal-сборка (arm64 + x86_64), стабильная самоподписанная подпись для TCC, документация. Осталась ручная проверка видимости на реальном звонке.
>
> Платформы — macOS и Windows x64 (MVP).
>
> Полный план: [PLAN.md](PLAN.md).

[Voicer Cloud — выдача токенов, продление и блокировка доступа](backend/ACCESS.md)

## Voicer Cloud на macOS

Откройте `voicer.app` и введите персональный токен Voicer. Приложение сохранит
токен и идентификатор устройства в macOS Keychain. Если токен уже используется
на Windows, сначала нажмите «Выйти и отвязать устройство» на старом компьютере.

В настройках видны срок действия, оставшиеся минуты и секунды аудио и число
ответов. Баланс приходит с сервера при открытии настроек и по кнопке «Обновить».
Предварительная расшифровка тоже расходует секунды. Аудио, а при запросе ответа
и контекст беседы, передаются через Cloudflare в AITunnel. Используйте приложение
с согласия участников. Для звука разрешите запись экрана и системного аудио в macOS.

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
- Ответ LLM по `⌘⇧A`: стриминг в оверлей, учёт темы, навыков, промпта и последних трёх реплик.
- Провайдеры: OpenAI-совместимый (OpenAI, OpenRouter, DeepSeek, vLLM), Anthropic, Gemini.
- Отмена ответа, повторный запрос, понятные ошибки ключа/авторизации без остановки транскрипта.
- Контекст (тема, навыки, промпт, язык, формат) сохраняется между запусками.
- Пресеты контекста: сохранение, переключение и удаление профилей под разные собеседования.
- Ключи Deepgram и LLM хранятся в macOS Keychain; переменные окружения остаются как fallback.
- Выбор LLM-провайдера, модели и base URL в настройках с сохранением в JSON.
- Universal-сборка: один `.app` для Apple Silicon и Intel.
- Стабильная самоподписанная подпись: разрешение Screen Recording не сбрасывается при пересборках.

## Чего ещё нет

- Нотаризации Apple и DMG-установщика (после MVP-0).
- Скриншотов, истории, мок-интервью.
- Автоматической проверки видимости на реальном звонке — нужен ручной тест в Zoom/Meet.

## Windows x64

Распакуй артефакт **voicer-windows-x64** из GitHub Actions и запусти **Voicer.exe**.
Нужен Microsoft Edge WebView2 Runtime. Файл без цифровой подписи. В настройках
введи ключи Deepgram и модели. Ключи хранятся в диспетчере учётных данных Windows,
настройки — в `%APPDATA%/Voicer/settings.json`.

Повторный запуск показывает уже открытое окно Voicer. В трее остаётся один значок.
Чтобы полностью закрыть приложение, выбери «Выход» в меню значка или нажми Alt+F4 в окне Voicer.

- Ctrl+Shift+L запускает и останавливает прослушивание.
- Ctrl+Shift+A запрашивает ответ, Ctrl+Shift+H скрывает и показывает окно.
- Если сочетание занято, пользуйся кнопками панели и меню значка в трее.

WASAPI Loopback получает весь звук стандартного устройства вывода, включая другие
приложения. Микрофон не используется. После переключения устройства останови и снова
запусти прослушивание. При настроенном Deepgram звук передаётся на распознавание.
Используй приложение с согласия участников.

### Nova-3 и DeepSeek через AITunnel

Для запуска Windows-сборки из репозитория положи Voicer.exe в bin, закрой предыдущий
экземпляр и создай в корне проекта `.env.local` со своими ключами.

```dotenv
VOICER_STT_PROVIDER=aitunnel
AITUNNEL_STT_API_KEY=
VOICER_LLM_PROVIDER=openai
VOICER_LLM_BASE_URL=https://api.aitunnel.ru/v1
VOICER_LLM_MODEL=deepseek-v4.1-flash-1214
OPENAI_API_KEY=
```

Запуск из корня проекта — `powershell -NoProfile -File scripts/run-aitunnel.ps1`.
Этот способ запуска использует ключи из файла и отключает системное хранилище
на время работы процесса. Без выбора AITunnel по умолчанию работает прямой Deepgram.

При прослушивании Voicer передаёт фрагменты системного звука в AITunnel.
Черновик запрашивается после первой секунды речи и далее примерно раз в две секунды.
Повторная обработка аудио увеличивает расход. Фраза завершается при паузе около
200 мс, по достижении 12 секунд или при запросе ответа по транскрипту.
Кнопка «Ответить» дожидается итоговой расшифровки и передаёт модели до трёх
последних реплик. Введённый вручную вопрос имеет приоритет.

### Проверка демонстрации экрана

Для исключения панели из захвата нужна Windows 10 версии 2004 или новее.
Перед каждым показом скрытого окна Voicer заново устанавливает защиту Windows.
Если система не подтверждает её, приложение оставляет окно скрытым.
Конкретный способ захвата может не учитывать эту настройку.

Проверь результат со стороны зрителя в Discord до работы с личными данными.
Проверь первый показ, три цикла Ctrl+Shift+H, переход в настройки и обратно.
Если окно всё равно видно, демонстрируй отдельное окно приложения.

Локальный тест системного захвата — `pwsh -File scripts/check-capture.ps1`. Закрой другие экземпляры Voicer перед запуском.

### Сборка Windows из PowerShell

Нужны Go 1.26+ x64, Node.js 22 с npm и Wails CLI v3.0.0 в PATH.

~~~powershell
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
npm ci --prefix frontend
npm run build --prefix frontend
go test ./...
wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -info build/windows/info.json -out wails_windows_amd64.syso
go build -tags production -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o bin/Voicer.exe .
~~~

Для проверки на устройстве задай `VOICER_WASAPI_TEST=1` и `VOICER_WASAPI_STREAM_TEST=1`
в окружении, включи воспроизведение и выполни `go test -count=1 ./internal/audio`.
Проверка хранилища через `VOICER_KEYCHAIN_TEST=1` и `go test -count=1 ./internal/secrets`
создаёт и удаляет временную запись.

## Требования macOS

- macOS 14+ (проверено на macOS 26.7.2).
- Go 1.26+ (установлен 1.27.3).
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`.
- Node.js + npm (установлен Node 26.13.1).
- Xcode Command Line Tools: нужны `swiftc` для аудио-хелпера и подпись `.app`.
- Для Voicer Cloud нужен персональный токен. Следующие два пункта относятся к локальному режиму.
- Ключ Deepgram для транскрипции.
- Ключ одного LLM-провайдера для ответов: OpenAI, Anthropic или Gemini.

## Сессии и профили LLM

После остановки захвата можно задать вопрос по последнему разговору. Новый успешный
запуск очищает реплики, черновик вопроса и ответ, отменяет текущую генерацию.
Если захват не запустился, разговор сохраняется.

Модель и Base URL сохраняются отдельно для каждого провайдера. Выбери провайдера
и сохрани его настройки перед переключением. В авторежиме используются стандартные
адреса и модели. Для переопределения адреса через окружение укажи вместе
`VOICER_LLM_PROVIDER` и `VOICER_LLM_BASE_URL`. Без явного провайдера в окружении
адрес из переменной игнорируется.

Тесты интерфейса после установки зависимостей — `npm test --prefix frontend`.

## Сборка и запуск

```bash
export PATH="$HOME/go/bin:/opt/homebrew/bin:$PATH"

npm install --prefix frontend
wails3 build          # бинарник + bin/audiocap
wails3 package        # .app: bin/voicer.app (хелпер копируется внутрь)
wails3 task package:universal   # universal .app (arm64 + x86_64)

open bin/voicer.app
```

Стандартная сборка на Mac использует тот же Worker, что и Windows Cloud.
Адрес задаётся в `build/darwin/Taskfile.yml`. Ключи провайдеров для неё не нужны.

Для локальной сборки со своими ключами выполните `wails3 task package VOICER_LOCAL=true`.
Она заменит приложение в `bin`. Для разработки используйте `./scripts/run.sh dev`.
В локальном режиме ключи из Keychain имеют приоритет над `.env.local`.
Инструкции ниже по настройке ключей и моделей относятся к локальному режиму.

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

## Universal-сборка и стабильная подпись

`wails3 task package:universal` собирает `bin/voicer.app` под arm64 и x86_64. Задача
`package` собирает только текущую архитектуру — для релиза используй universal.

Одноразовая настройка самоподписанного сертификата:

```bash
./scripts/signing/setup.sh
```

Скрипт создаёт отдельный keychain `~/Library/Keychains/voicer-signing.keychain-db`
с сертификатом `Voicer Self-Signed`, добавляет его в user search list и доверяет
сертификату подпись кода. Пароль keychain генерируется случайно и лежит рядом в
`voicer-signing.password` с правами `0600` (вне репозитория). Логин-keychain и его
пароль не используются.

После этого `wails3 package` и `wails3 task package:universal` подписывают хелпер и
приложение автоматически. Проверить:

```bash
codesign --verify --deep --strict bin/voicer.app
codesign -d -r- bin/voicer.app     # designated requirement привязан к сертификату
lipo -archs bin/voicer.app/Contents/MacOS/voicer
```

Почему это важно: у ad-hoc подписи designated requirement меняется при каждой сборке,
и macOS заново спрашивает Screen Recording. У сертификата требование стабильно
(`identifier + certificate leaf`), поэтому разрешение сохраняется между пересборками.
При переходе с ad-hoc на сертификат разрешение нужно выдать **один раз** заново.

Без сертификата сборка не падает: `scripts/signing/sign.sh` откатывается на ad-hoc
и печатает подсказку. Переопределения: `VOICER_SIGN_IDENTITY`, `VOICER_SIGN_KEYCHAIN`,
`VOICER_SIGN_PASSWORD_FILE`. Нотаризация Apple и DMG в MVP-0 не делаются.

## Разрешение Screen Recording

При первом запуске нажми «Слушать»: macOS покажет запрос на запись экрана и системного
звука. Если запрос не появился или доступ был отклонён:

1. Открой настройки из баннера ошибки или из Settings → «Настройки macOS».
2. System Settings → Privacy & Security → **Screen & System Audio Recording** → включи Voicer.
3. Перезапусти приложение: macOS применяет разрешение не сразу.

Важно: подпись должна быть стабильной. Если собрать `.app` без сертификата (ad-hoc),
каждый пересобранный бинарник может выглядеть для TCC как новое приложение, и macOS
попросит разрешение снова. Для обычной работы используй `./scripts/signing/setup.sh`:
после одноразовой выдачи разрешения пересборки его не сбрасывают.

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
  последние три реплики транскрипта. Модель ищет последний содержательный вопрос, включая уточнения.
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

## CI

GitHub Actions workflow: `.github/workflows/ci.yml`. Запускается на push в `main`/`dev`,
на pull request и вручную (`workflow_dispatch`).

- **Go checks** (macOS): `gofmt`, `golangci-lint run ./...` (конфиг `.golangci.yml`,
  версия закреплена `v2.15.0`), `go vet ./...`, `go test ./... -race -count=1`.
- **Frontend build** (Ubuntu): `npm ci` и `npm run build` (`tsc` + Vite).
- **Universal macOS package** (macOS): установка Wails CLI, `wails3 task package:universal`,
  проверка `lipo` для arm64 + x86_64, `codesign --verify --deep --strict`, выгрузка
  `voicer-universal` артефактом на 14 дней.

Live-тесты Deepgram и ScreenCaptureKit в CI не запускаются: нужны реальные ключи,
разрешение и звук. Они остаются opt-in (`VOICER_DEEPGRAM_LIVE=1`, `VOICER_AUDIO_TEST=1`).
Секреты в workflow не передаются.

Локальный эквивалент:

```bash
gofmt -l main.go internal
golangci-lint run ./...
go vet ./...
go test ./... -race -count=1
npm ci --prefix frontend && npm run build --prefix frontend
wails3 generate bindings -f '-tags production -trimpath -buildvcs=false -ldflags="-w -s"' -clean=true -ts -i
git diff --exit-code -- frontend/bindings
wails3 task package:universal
codesign --verify --deep --strict bin/voicer.app
```

## Проверки шагов 2–6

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
- `wails3 build` и `wails3 package` проходят; universal-сборка:
  `wails3 task package:universal`; хелпер лежит в `bin/voicer.app/Contents/MacOS/audiocap`.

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

Шаг 6 проверен:

- `wails3 task package:universal` собирает `bin/voicer.app`, у приложения и хелпера
  `lipo -archs` показывает `x86_64 arm64`;
- `codesign --verify --deep --strict bin/voicer.app` проходит;
- designated requirement привязан к сертификату и не меняется между пересборками:
  `identifier "dev.north.voicer" and certificate leaf = H"…"`;
- после пересборки universal-приложения захват звука и Deepgram работают без повторной
  выдачи разрешения (при первом переходе с ad-hoc разрешение выдаётся один раз);
- автоматическая проверка оверлея на запущенном приложении:

```bash
./scripts/check-overlay.sh
# owner=Voicer layer=3 sharing=0 bounds={ Height = 560; Width = 380; ... }
```

- `scripts/check-overlay.sh` завершается ошибкой, если окно не floating или попадает
  в захват экрана (`sharing != 0`).

## Проверка на реальном звонке

Автоматическая проверка подтверждает layer и `sharing=0`, но не заменяет звонок.
Ручной чек-лист:

1. Запусти Voicer из `bin/voicer.app` и выдай Screen Recording.
2. Начни тестовый звонок в Zoom/Meet/Teams, включи шаринг экрана.
3. Убедись, что оверлей виден тебе, но **не виден** в превью шаринга и собеседнику.
4. Включи «Слушать»: в логе должны идти `audio flowing`, `stt connected`, реплики собеседника.
5. Нажми `⌘⇧A`: ответ должен стримиться в оверлей с учётом сохранённого контекста.
6. Проверь `⌘⇧L` (старт/стоп) и `⌘⇧H` (скрыть/показать) во время звонка.

Если на конкретном способе шаринга оверлей всё же виден, это ограничение macOS —
запиши приложение и метод захвата в issue, см. раздел рисков в [PLAN.md](PLAN.md).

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
├── scripts/
│   ├── run.sh                   # запуск с .env.local
│   ├── check-overlay.sh         # проверка layer/sharing у запущенного окна
│   ├── window-info.swift        # дамп on-screen окон Voicer
│   └── signing/                 # сертификат, keychain и подпись .app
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

MVP-0 готов: осталась ручная проверка на реальном звонке по чек-листу выше. Дальше —
roadmap после MVP-0 из [PLAN.md](PLAN.md): проверка Windows на реальных звонках, скриншоты, история, TTS.
