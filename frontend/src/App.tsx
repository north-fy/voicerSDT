import {useEffect, useRef, useState} from 'react'
import {Events, Window} from '@wailsio/runtime'
import {AppService} from '../bindings/github.com/north/voicer/internal/services'
import type {ErrorPayload} from '../bindings/github.com/north/voicer/internal/services'
import {
  AnswerDelta,
  AnswerDone,
  AnswerStart,
  AudioLevel,
  Error as ErrorEvent,
  State as StateEvent,
  UiView,
} from '../bindings/events'

type View = 'assistant' | 'settings'

type Turn = {
  role: 'interviewer' | 'candidate'
  text: string
}

type PermissionState = 'unknown' | 'granted' | 'denied'

const dragStyle = {'--wails-draggable': 'drag'} as React.CSSProperties

const levelWeights = [0.45, 0.85, 1, 0.62]

function LevelBars({level, live}: { level: number; live: boolean }) {
  return (
    <span className={`level ${live ? 'is-live' : ''}`} aria-hidden="true">
      {levelWeights.map((weight, index) => (
        <i
          key={index}
          style={live ? {height: `${3 + Math.round(level * 15 * weight)}px`} : undefined}
        />
      ))}
    </span>
  )
}

function App() {
  const [expanded, setExpanded] = useState(true)
  const [view, setView] = useState<View>('assistant')
  const [sessionState, setSessionState] = useState('idle')
  const [turns, setTurns] = useState<Turn[]>([])
  const [answer, setAnswer] = useState('')
  const [answering, setAnswering] = useState(false)
  const [input, setInput] = useState('')
  const [level, setLevel] = useState(0)
  const [captureActive, setCaptureActive] = useState(false)
  const [busy, setBusy] = useState(false)
  const [audioError, setAudioError] = useState<ErrorPayload | null>(null)
  const [permission, setPermission] = useState<PermissionState>('unknown')

  // Context fields are local-only for now; persistence lands in step 5.
  const [topic, setTopic] = useState('Go backend, senior')
  const [skills, setSkills] = useState('Go, PostgreSQL, Kubernetes, gRPC')
  const [prompt, setPrompt] = useState('Отвечай как практикующий инженер, кратко и по делу.')

  const scrollRef = useRef<HTMLDivElement | null>(null)

  const refreshPermission = () => {
    void AppService.ScreenRecordingGranted().then((granted) => {
      setPermission(granted ? 'granted' : 'denied')
    })
  }

  useEffect(() => {
    const offState = Events.On(StateEvent, (event) => {
      setSessionState(event.data)
      void AppService.CaptureActive().then(setCaptureActive)
      if (event.data === 'idle') {
        setLevel(0)
      }
      if (event.data === 'listening') {
        setAudioError(null)
        setPermission('granted')
      }
    })
    const offStart = Events.On(AnswerStart, (event) => {
      const question = event.data.trim()
      setView('assistant')
      setAnswer('')
      setAnswering(true)
      if (question) {
        setTurns((prev) => [...prev, {role: 'interviewer', text: question}])
      }
    })
    const offDelta = Events.On(AnswerDelta, (event) => {
      setAnswer((prev) => prev + event.data)
    })
    const offDone = Events.On(AnswerDone, () => {
      setAnswering(false)
    })
    const offView = Events.On(UiView, (event) => {
      setExpanded(true)
      void AppService.SetExpanded(true)
      if (event.data === 'settings') {
        setView('settings')
      }
      refreshPermission()
    })
    const offLevel = Events.On(AudioLevel, (event) => {
      setLevel(typeof event.data === 'number' ? event.data : 0)
    })
    const offError = Events.On(ErrorEvent, (event) => {
      const payload = event.data as ErrorPayload
      setAudioError(payload)
      setExpanded(true)
      setView('assistant')
      void AppService.SetExpanded(true)
      if (payload.code === 'screen_recording_denied') {
        setPermission('denied')
      }
    })

    void AppService.State().then(setSessionState)
    void AppService.CaptureActive().then(setCaptureActive)
    void AppService.LastError().then((lastError) => {
      if (lastError) {
        setAudioError(lastError)
        if (lastError.code === 'screen_recording_denied') {
          setPermission('denied')
        }
      }
    })
    void AppService.SetExpanded(true)
    refreshPermission()

    return () => {
      offState()
      offStart()
      offDelta()
      offDone()
      offView()
      offLevel()
      offError()
    }
  }, [])

  useEffect(() => {
    const node = scrollRef.current
    if (node) {
      node.scrollTop = node.scrollHeight
    }
  }, [answer, turns])

  useEffect(() => {
    if (!captureActive) {
      setLevel(0)
      return
    }
    // If level events stop (helper died), fade the meter instead of freezing it.
    const timer = setInterval(() => {
      setLevel((current) => (current > 0.02 ? current * 0.7 : 0))
    }, 250)
    return () => clearInterval(timer)
  }, [captureActive])

  const listening = captureActive

  const expand = () => {
    setExpanded(true)
    void AppService.SetExpanded(true)
  }

  const collapse = () => {
    setExpanded(false)
    setView('assistant')
    void AppService.SetExpanded(false)
  }

  const toggleListening = async () => {
    if (busy) {
      return
    }
    setBusy(true)
    try {
      const state = await AppService.ToggleListening()
      setSessionState(state)
      setCaptureActive(await AppService.CaptureActive())
      if (state === 'listening') {
        setAudioError(null)
        setPermission('granted')
      }
    } catch (error) {
      setAudioError({
        code: 'audio_request_failed',
        message: error instanceof Error ? error.message : String(error),
      })
    } finally {
      setBusy(false)
    }
  }

  const openAudioSettings = () => {
    void AppService.OpenAudioSettings()
  }

  const requestPermission = async () => {
    try {
      const granted = await AppService.RequestScreenRecordingPermission()
      setPermission(granted ? 'granted' : 'denied')
      refreshPermission()
    } catch {
      refreshPermission()
    }
  }

  const ask = () => {
    const question = input.trim()
    setInput('')
    setView('assistant')
    void AppService.Ask(question)
  }

  const cancel = () => {
    void AppService.Cancel()
    setAnswering(false)
  }

  const hide = () => {
    void Window.Hide()
  }

  const statusText = answering
    ? 'Отвечаю'
    : sessionState === 'listening'
      ? 'Слушаю'
      : 'Готов'

  if (!expanded) {
    return (
      <div className="app">
        <div className="pill" style={dragStyle}>
          <span className={`status-dot ${listening ? 'is-live' : ''}`}/>
          <span className="brand">Voicer</span>
          <span className="pill-status">{statusText}</span>
          <LevelBars level={level} live={captureActive}/>
          <button className="icon-btn no-drag" title="Развернуть" onClick={expand}>
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                 strokeLinecap="round" strokeLinejoin="round">
              <polyline points="6 15 12 9 18 15"/>
            </svg>
          </button>
          <button className="icon-btn no-drag" title="Скрыть" onClick={hide}>
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                 strokeLinecap="round" strokeLinejoin="round">
              <line x1="18" y1="6" x2="6" y2="18"/>
              <line x1="6" y1="6" x2="18" y2="18"/>
            </svg>
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="app">
      <div className="panel">
        <header className="panel-header" style={dragStyle}>
          <span className={`status-dot ${listening ? 'is-live' : ''}`}/>
          <span className="brand">Voicer</span>
          <span className="pill-status">{statusText}</span>
          <LevelBars level={level} live={captureActive}/>
          <div className="header-actions no-drag">
            <button
              className={`icon-btn ${view === 'settings' ? 'is-active' : ''}`}
              title="Настройки"
              onClick={() => setView(view === 'settings' ? 'assistant' : 'settings')}
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                   strokeLinecap="round" strokeLinejoin="round">
                <circle cx="12" cy="12" r="3"/>
                <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.09a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.09a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.09a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>
              </svg>
            </button>
            <button className="icon-btn" title="Свернуть" onClick={collapse}>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                   strokeLinecap="round" strokeLinejoin="round">
                <polyline points="6 9 12 15 18 9"/>
              </svg>
            </button>
            <button className="icon-btn" title="Скрыть" onClick={hide}>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                   strokeLinecap="round" strokeLinejoin="round">
                <line x1="18" y1="6" x2="6" y2="18"/>
                <line x1="6" y1="6" x2="18" y2="18"/>
              </svg>
            </button>
          </div>
        </header>

        {audioError && (
          <div className="error-banner">
            <div className="error-body">
              <strong>Захват звука не запустился</strong>
              <p>
                {audioError.code === 'screen_recording_denied'
                  ? 'Нет доступа к записи системного звука. Выдай Voicer разрешение Screen & System Audio Recording и перезапусти приложение.'
                  : audioError.message}
              </p>
              {audioError.code === 'screen_recording_denied' && (
                <p className="error-hint">
                  System Settings → Privacy &amp; Security → Screen &amp; System Audio Recording.
                </p>
              )}
            </div>
            <div className="error-actions">
              {audioError.code === 'screen_recording_denied' && (
                <button className="ghost-btn" onClick={openAudioSettings}>
                  Настройки macOS
                </button>
              )}
              <button className="primary-btn" onClick={toggleListening} disabled={busy}>
                {busy ? 'Запуск…' : 'Повторить'}
              </button>
              <button className="icon-btn" title="Закрыть" onClick={() => setAudioError(null)}>
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                     strokeLinecap="round" strokeLinejoin="round">
                  <line x1="18" y1="6" x2="6" y2="18"/>
                  <line x1="6" y1="6" x2="18" y2="18"/>
                </svg>
              </button>
            </div>
          </div>
        )}

        {view === 'assistant' ? (
          <>
            <main className="panel-body" ref={scrollRef}>
              {turns.length === 0 && (
                <div className="empty">
                  <p>
                    {captureActive
                      ? 'Звук идёт: индикатор уровня реагирует на системный звук.'
                      : 'Системный звук ещё не захватывается.'}
                  </p>
                  <p className="hint">
                    Нажми «Слушать» — Voicer начнёт читать звук собеседника. Транскрипция
                    появится на шаге 3.
                  </p>
                  <p className="hint">
                    Хоткеи: <kbd>⌘⇧A</kbd> — ответ, <kbd>⌘⇧L</kbd> — слушать,{' '}
                    <kbd>⌘⇧H</kbd> — скрыть.
                  </p>
                </div>
              )}

              {turns.map((turn, index) => (
                <div className="turn" key={index}>
                  <span className="turn-role">
                    {turn.role === 'interviewer' ? 'Собеседник' : 'Вы'}
                  </span>
                  <p>{turn.text}</p>
                </div>
              ))}

              {(answer || answering) && (
                <div className="answer">
                  <div className="answer-head">
                    <span>Ответ</span>
                    {answering && <span className="answer-live">стриминг</span>}
                  </div>
                  <p>
                    {answer}
                    {answering && <span className="caret"/>}
                  </p>
                </div>
              )}
            </main>

            <footer className="panel-footer">
              <div className="input-row">
                <input
                  className="question-input"
                  placeholder="Вопрос или заметка…"
                  value={input}
                  onChange={(event) => setInput(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter' && !event.shiftKey) {
                      event.preventDefault()
                      ask()
                    }
                  }}
                />
                {answering ? (
                  <button className="primary-btn is-stop" onClick={cancel} title="Остановить">
                    Стоп
                  </button>
                ) : (
                  <button className="primary-btn" onClick={ask} title="Ответить (⌘⇧A)">
                    Ответ
                  </button>
                )}
              </div>
              <div className="footer-row">
                <button
                  className={`listen-btn ${captureActive ? 'is-live' : ''}`}
                  onClick={toggleListening}
                  disabled={busy}
                >
                  <span className="status-dot"/>
                  {busy
                    ? 'Запуск…'
                    : captureActive
                      ? 'Остановить'
                      : 'Слушать'}
                </button>
                <span className="shortcut-hint">⌘⇧A — ответ</span>
              </div>
            </footer>
          </>
        ) : (
          <main className="panel-body settings">
            <h2>Контекст</h2>
            <label>
              Тема
              <input value={topic} onChange={(event) => setTopic(event.target.value)}/>
            </label>
            <label>
              Навыки
              <input value={skills} onChange={(event) => setSkills(event.target.value)}/>
            </label>
            <label>
              Промпт
              <textarea
                rows={4}
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
              />
            </label>
            <p className="settings-note">
              Поля пока локальные: сохранение, пресеты и Keychain появятся на шаге 5.
            </p>
            <section className="permission-card">
              <div className="permission-head">
                <span className={`status-dot ${permission === 'granted' ? 'is-live' : ''}`}/>
                <span className="permission-title">Запись системного звука</span>
                <span className={`permission-state is-${permission}`}>
                  {permission === 'granted'
                    ? 'разрешено'
                    : permission === 'denied'
                      ? 'нет доступа'
                      : 'неизвестно'}
                </span>
              </div>
              <div className="permission-actions">
                <button className="ghost-btn" onClick={openAudioSettings}>
                  Настройки macOS
                </button>
                <button className="ghost-btn" onClick={requestPermission}>
                  Запросить доступ
                </button>
                <button className="ghost-btn" onClick={refreshPermission}>
                  Проверить
                </button>
              </div>
              <p className="settings-note">
                После выдачи доступа перезапусти Voicer: macOS применяет разрешение не сразу.
              </p>
            </section>
            <button className="primary-btn" onClick={() => setView('assistant')}>
              Назад
            </button>
          </main>
        )}
      </div>
    </div>
  )
}

export default App
