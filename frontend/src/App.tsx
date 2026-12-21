import {useEffect, useRef, useState} from 'react'
import {DocumentPanel} from './DocumentPanel'
import {extract, type Attachment} from './documents'
import {ErrorBanner} from './ErrorBanner'
import {LevelBars} from './LevelBars'
import {ProviderFields, useProviderSettings} from './ProviderFields'
import {Application, Events, Window} from '@wailsio/runtime'
import {AppService} from '../bindings/github.com/north/voicer/internal/services'
import type {
  CloudAccount,
  ErrorPayload,
  FinalPayload,
  KeysStatusPayload,
  LLMStatusPayload,
  PartialPayload,
  PresetPayload,
  STTStatusPayload,
  SettingsPayload,
} from '../bindings/github.com/north/voicer/internal/services'
import {
  AnswerDelta,
  AnswerDone,
  AnswerStart,
  AudioLevel,
  Error as ErrorEvent,
  SessionStarted,
  State as StateEvent,
  SttStatus,
  TranscriptFinal,
  TranscriptPartial,
  UiView,
} from '../bindings/events'

const windows = navigator.platform.startsWith('Win')
const shortcut = windows ? 'Ctrl+Shift+' : '⌘⇧'
const vault = windows ? 'Диспетчер учётных данных Windows' : 'macOS Keychain'
const settingsPath = windows ? '%APPDATA%/Voicer/settings.json' : '~/Library/Application Support/Voicer/settings.json'

type View = 'assistant' | 'settings'

type Turn = {
  role: 'interviewer' | 'candidate'
  text: string
}

type PermissionState = 'unknown' | 'granted' | 'denied'

const sttStateLabels: Record<string, string> = {
  connecting: 'подключение…',
  connected: 'live',
  reconnecting: 'переподключение…',
  stopped: 'выкл.',
  unavailable: 'выкл.',
  error: 'ошибка',
}

const dragStyle = {'--wails-draggable': 'drag'} as React.CSSProperties



function App() {
  const [documents, setDocuments] = useState<Attachment[]>([])
  const [reading, setReading] = useState(false)
  const [documentError, setDocumentError] = useState('')
  const [account, setAccount] = useState<CloudAccount | null>(null)
  const [token, setToken] = useState('')
  const [cloudBusy, setCloudBusy] = useState(false)
  const [cloudError, setCloudError] = useState('')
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
  const [interim, setInterim] = useState('')
  const [sttState, setSttState] = useState('')
  const [sttMessage, setSttMessage] = useState('')
  const [deepgramKey, setDeepgramKey] = useState<boolean | null>(null)
  const [llmStatus, setLlmStatus] = useState<LLMStatusPayload | null>(null)
  const [keysStatus, setKeysStatus] = useState<KeysStatusPayload | null>(null)

  // Persisted profile, presets and provider preference.
  const [topic, setTopic] = useState('Go backend, senior')
  const [skills, setSkills] = useState('Go, PostgreSQL, Kubernetes, gRPC')
  const [prompt, setPrompt] = useState('Отвечай как практикующий инженер, кратко и по делу.')
  const [language, setLanguage] = useState('ru')
  const [style, setStyle] = useState('кратко, структурированно, готовыми к произнесению фразами')
  const providerSettings = useProviderSettings()
  const {provider, model, baseUrl, llmDraft, setLlmDraft, loadProvider} = providerSettings
  const [presets, setPresets] = useState<PresetPayload[]>([])
  const [selectedPreset, setSelectedPreset] = useState('')
  const [presetName, setPresetName] = useState('')

  // Key management and settings feedback.
  const [deepgramDraft, setDeepgramDraft] = useState('')
  const [keyBusy, setKeyBusy] = useState('')
  const [keyMessage, setKeyMessage] = useState('')
  const [settingsSaved, setSettingsSaved] = useState(false)
  const [settingsError, setSettingsError] = useState<string | null>(null)

  const scrollRef = useRef<HTMLDivElement | null>(null)

  const applySettings = (cfg: SettingsPayload) => {
    setTopic(cfg.context?.topic ?? '')
    setSkills(cfg.context?.skills ?? '')
    setPrompt(cfg.context?.prompt ?? '')
    setLanguage(cfg.context?.language || 'ru')
    setStyle(cfg.context?.style ?? '')
    loadProvider(cfg)
    setPresets(cfg.presets ?? [])
  }

  const loadSettings = () => {
    void AppService.Settings().then(applySettings).catch(() => undefined)
  }

  const refreshKeys = () => {
    void AppService.KeysStatus().then(setKeysStatus)
  }

  const refreshAllKeys = () => {
    refreshKeys()
    refreshSTT()
    refreshLLM()
  }

  const refreshPermission = () => {
    void AppService.ScreenRecordingGranted().then((granted) => {
      setPermission(granted ? 'granted' : 'denied')
    })
  }

  const refreshSTT = () => {
    void AppService.DeepgramKeyPresent().then(setDeepgramKey)
    void AppService.STTStatus().then((status) => {
      setSttState(status.state ?? '')
      setSttMessage(status.message ?? '')
    })
  }

  const refreshLLM = () => {
    void AppService.LLMStatus().then(setLlmStatus)
  }

  useEffect(() => {
    let restoreTranscript = true
    const offSession = Events.On(SessionStarted, () => {
      restoreTranscript = false
      setTurns([])
      setInterim('')
      setInput('')
      setAnswer('')
      setAnswering(false)
      setAudioError(null)
    })
    const offState = Events.On(StateEvent, (event) => {
      setSessionState(event.data)
      void AppService.CaptureActive().then(setCaptureActive)
      if (event.data === 'idle') {
        setLevel(0)
        setInterim('')
      }
      if (event.data === 'listening') {
        setInterim('')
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
    const offDone = Events.On(AnswerDone, (event) => {
      if (typeof event.data === 'string' && event.data) {
        setAnswer(event.data)
      }
      setAnswering(false)
    })
    const offView = Events.On(UiView, (event) => {
      setExpanded(true)
      void AppService.SetExpanded(true)
      if (event.data === 'settings') {
        setView('settings')
        loadSettings()
        refreshKeys()
      }
      refreshPermission()
    })
    const offLevel = Events.On(AudioLevel, (event) => {
      setLevel(typeof event.data === 'number' ? event.data : 0)
    })
    const offPartial = Events.On(TranscriptPartial, (event) => {
      const payload = event.data as PartialPayload
      setInterim(payload?.text ?? '')
    })
    const offFinal = Events.On(TranscriptFinal, (event) => {
      const payload = event.data as FinalPayload
      const text = (payload?.text ?? '').trim()
      setInterim('')
      if (text) {
        setTurns((prev) => [...prev, {role: 'interviewer', text}])
      }
    })
    const offSttStatus = Events.On(SttStatus, (event) => {
      const payload = event.data as STTStatusPayload
      setSttState(payload?.state ?? '')
      setSttMessage(payload?.message ?? '')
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
    void AppService.Transcript().then((items) => {
      if (restoreTranscript && items && items.length > 0) {
        setTurns(items.map((item) => ({role: 'interviewer' as const, text: item.text})))
      }
    })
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
    loadSettings()
    refreshSTT()
    refreshLLM()
    refreshKeys()

    return () => {
      restoreTranscript = false
      offSession()
      offState()
      offStart()
      offDelta()
      offDone()
      offView()
      offLevel()
      offPartial()
      offFinal()
      offSttStatus()
      offError()
    }
  }, [])

  useEffect(() => {
    const node = scrollRef.current
    if (node) {
      node.scrollTop = node.scrollHeight
    }
  }, [answer, turns, interim])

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
        // A missing STT key is reported right after capture starts; do not
        // hide that banner here. Capture errors are cleared by the state event.
        setPermission('granted')
      }
      refreshSTT()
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

  const saveSettings = async () => {
    setSettingsError(null)
    try {
      const cfg = await AppService.SaveSettings({
        context: {topic, skills, prompt, language, style},
        provider,
        model,
        baseUrl,
      })
      applySettings(cfg)
      setSettingsSaved(true)
      refreshLLM()
      window.setTimeout(() => setSettingsSaved(false), 1800)
    } catch (error) {
      setSettingsError(error instanceof Error ? error.message : String(error))
    }
  }

  const applyPreset = (id: string) => {
    setSelectedPreset(id)
    const preset = presets.find((item) => item.id === id)
    if (!preset) {
      return
    }
    setTopic(preset.context.topic)
    setSkills(preset.context.skills)
    setPrompt(preset.context.prompt)
    setLanguage(preset.context.language || 'ru')
    setStyle(preset.context.style)
    setSettingsSaved(false)
  }

  const savePreset = async () => {
    const name = presetName.trim()
    if (!name) {
      return
    }
    setSettingsError(null)
    try {
      const cfg = await AppService.SavePreset(name, {topic, skills, prompt, language, style})
      applySettings(cfg)
      const created = (cfg.presets ?? []).find(
        (item) => item.name.toLowerCase() === name.toLowerCase(),
      )
      if (created) {
        setSelectedPreset(created.id)
      }
      setPresetName('')
      setKeyMessage(`Пресет «${name}» сохранён`)
    } catch (error) {
      setSettingsError(error instanceof Error ? error.message : String(error))
    }
  }

  const deletePreset = async () => {
    if (!selectedPreset) {
      return
    }
    setSettingsError(null)
    try {
      const cfg = await AppService.DeletePreset(selectedPreset)
      applySettings(cfg)
      setSelectedPreset('')
      setKeyMessage('Пресет удалён')
    } catch (error) {
      setSettingsError(error instanceof Error ? error.message : String(error))
    }
  }

  const saveKey = async (name: string) => {
    const value = (name === 'deepgram' ? deepgramDraft : llmDraft).trim()
    if (!value) {
      return
    }
    setKeyBusy(name)
    setSettingsError(null)
    try {
      await AppService.SetKey(name, value)
      if (name === 'deepgram') {
        setDeepgramDraft('')
      } else {
        setLlmDraft('')
      }
      setKeyMessage('Ключ сохранён — ' + vault)
      refreshAllKeys()
    } catch (error) {
      setSettingsError(error instanceof Error ? error.message : String(error))
    } finally {
      setKeyBusy('')
    }
  }

  const deleteKey = async (name: string) => {
    setKeyBusy(name)
    setSettingsError(null)
    try {
      await AppService.DeleteKey(name)
      setKeyMessage('Ключ удалён')
      refreshAllKeys()
    } catch (error) {
      setSettingsError(error instanceof Error ? error.message : String(error))
    } finally {
      setKeyBusy('')
    }
  }

  const changeDocuments = async (keep: Attachment[], add: File[] = []) => {
    setReading(true)
    setDocumentError('')
    const next = [...keep]
    const errors: string[] = []
    try {
      for (const file of add) {
        if (next.length >= 5) {errors.push('Достигнут лимит в 5 файлов.'); break}
        if (next.some(d => d.name === file.name)) {
          errors.push(file.name + ' уже добавлен. Удалите прежнюю версию.')
          continue
        }
        try {
          next.push(await extract(file))
        } catch (e) {
          errors.push(file.name + ' — ' + (e instanceof Error ? e.message : 'Ошибка чтения'))
        }
      }
      await AppService.SetDocuments(next)
      setDocuments(next)
      setDocumentError(errors.join(' '))
    } catch (e) {
      setDocumentError('Не удалось обновить документы. ' + String(e))
    } finally {setReading(false)}
  }

  const analyze = () => {
    setView('assistant')
    void AppService.Ask({topic, skills, prompt, language, style,
      question: 'Проанализируй только приложенные файлы. Кратко изложи главное по каждому и выдели важные факты для дальнейших вопросов.'})
  }

  const ask = () => {
    const question = input.trim()
    setInput('')
    setView('assistant')
    void AppService.Ask({topic, skills, prompt, language, style, question})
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

  const keySourceText = (status?: { present: boolean; source?: string }) => {
    if (!status) {
      return 'проверка…'
    }
    if (!status.present) {
      return 'нет ключа'
    }
    return status.source === 'keychain' ? vault : 'переменная окружения'
  }

  const selectedKeyStatus =
    provider === 'openai'
      ? keysStatus?.openai
      : provider === 'anthropic'
        ? keysStatus?.anthropic
        : provider === 'gemini'
          ? keysStatus?.gemini
          : undefined

  async function accountAction(action: 'activate' | 'check' | 'logout') {
    setCloudBusy(true)
    setCloudError('')
    try {
      const result = await (action === 'activate' ? AppService.Activate(token.trim())
        : action === 'logout' ? AppService.Logout() : AppService.Account())
      setAccount(result)
      setToken('')
      if (result.enabled && result.id) refreshAllKeys()
      if (action === 'logout' || (result.enabled && !result.id && account?.id)) {
        setAnswering(false)
        setInterim('')
        setDocuments([])
        setDocumentError('')
        void AppService.SetDocuments([])
        if (action !== 'logout') {
          void AppService.StopListening()
          void AppService.Cancel()
        }
        setView('assistant')
        setAnswer('')
        setInput('')
        setTurns([])
      }
    } catch {
      setCloudError('Не удалось проверить доступ. Повторите попытку.')
    } finally {
      setCloudBusy(false)
    }
  }

  useEffect(() => { void AppService.SetDocuments([]); void accountAction('check') }, [])
  useEffect(() => {
    if (view === 'settings' && account?.id) void accountAction('check')
  }, [view])

  if (!account || (account.enabled && !account.id)) {
    return <div className="app"><div className="panel">
      <header className="panel-header" style={dragStyle}>
        <span className="brand">Voicer</span>
        <div className="header-actions no-drag">
          <button type="button" className="icon-btn" title="Закрыть Voicer" aria-label="Закрыть Voicer"
                  onClick={() => void Application.Quit()}>
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"
                 strokeLinecap="round" aria-hidden="true">
              <path d="M6 6l12 12M18 6L6 18"/>
            </svg>
          </button>
        </div>
      </header>
      <form className="settings" onSubmit={e => {e.preventDefault(); void accountAction('activate')}}>
        <h2>{account ? 'Вход в Voicer' : 'Проверяем доступ…'}</h2>
        {account && <>
          <label>Персональный токен
            <input type="password" placeholder="vc_…" value={token} autoComplete="off"
              onChange={e => setToken(e.target.value)} />
          </label>
          <p className="settings-note">Токен привязывается к этому устройству. При прослушивании аудио передаётся через Cloudflare в AITunnel. При запросе ответа отправляются профиль и контекст беседы.</p>
          <button type="submit" className="primary-btn" disabled={cloudBusy || !token.trim()}>Войти</button>
        </>}
        {(cloudError || account?.message) && <>
          <p className="settings-error">{cloudError || account?.message}</p>
          <button type="button" className="ghost-btn" disabled={cloudBusy} onClick={() => void accountAction('check')}>Повторить проверку</button>
        </>}
      </form>
    </div></div>
  }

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
          <ErrorBanner audioError={audioError} sessionState={sessionState} busy={busy}
                       openAudioSettings={openAudioSettings} toggleListening={toggleListening}
                       dismiss={() => setAudioError(null)}/>
        )}

        {view === 'assistant' ? (
          <>
            <main className="panel-body" ref={scrollRef}>
              {turns.length === 0 && !interim && (
                <div className="empty">
                  <p>
                    {captureActive
                      ? deepgramKey === false
                        ? 'Звук захватывается, но без ключа Deepgram речь не распознаётся.'
                        : sttState === 'reconnecting'
                          ? 'Связь с Deepgram восстанавливается…'
                          : 'Слушаю: транскрипт появится, как только собеседник заговорит.'
                      : 'Системный звук ещё не захватывается.'}
                  </p>
                  <p className="hint">
                    {deepgramKey === false
                      ? 'Открой настройки Voicer и добавь ключ Deepgram.'
                      : captureActive
                        ? sttMessage && sttState === 'error'
                          ? sttMessage
                          : 'Реплики собеседника появятся здесь по мере распознавания.'
                        : 'Нажми «Слушать» — Voicer начнёт распознавать речь собеседника.'}
                  </p>
                  <p className="hint">
                    Хоткеи: <kbd>{shortcut}A</kbd> — ответ, <kbd>{shortcut}L</kbd> — слушать,{' '}
                    <kbd>{shortcut}H</kbd> — скрыть.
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

              {interim && (
                <div className="turn is-interim">
                  <span className="turn-role">Собеседник</span>
                  <p>
                    {interim}
                    <span className="caret"/>
                  </p>
                </div>
              )}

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
              {(documents.length > 0 || reading) && <button className="document-link" onClick={() => setView('settings')}>
                {reading ? 'Читаю файлы…' : 'Файлов в контексте · ' + documents.length}
              </button>}
              <div className="input-row">
                <input
                  className="question-input"
                  placeholder="Вопрос или заметка…"
                  value={input}
                  onChange={(event) => setInput(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter' && !event.shiftKey && !reading) {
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
                  <button className="primary-btn" disabled={reading} onClick={ask} title={'Ответить (' + shortcut + 'A)'}>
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
                <span className="footer-meta">
                  {captureActive && sttState && (
                    <span
                      className={`stt-badge is-${sttState}`}
                      title={sttMessage || 'Deepgram streaming'}
                    >
                      <i/>
                      Deepgram {sttStateLabels[sttState] ?? sttState}
                    </span>
                  )}
                  <span className="shortcut-hint">{shortcut}A — ответ</span>
                </span>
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
                rows={3}
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
              />
            </label>
            <div className="settings-grid">
              <label>
                Язык ответа
                <select value={language} onChange={(event) => setLanguage(event.target.value)}>
                  <option value="ru">Русский</option>
                  <option value="en">English</option>
                </select>
              </label>
              <label>
                Формат
                <input value={style} onChange={(event) => setStyle(event.target.value)}/>
              </label>
            </div>

            <DocumentPanel files={documents} busy={reading || cloudBusy} error={documentError}
                           change={changeDocuments} analyze={analyze}/>

            <h2>Пресеты</h2>
            <div className="preset-row">
              <select
                value={selectedPreset}
                onChange={(event) => applyPreset(event.target.value)}
              >
                <option value="">— выбери пресет —</option>
                {presets.map((preset) => (
                  <option key={preset.id} value={preset.id}>{preset.name}</option>
                ))}
              </select>
              <button
                className="ghost-btn"
                onClick={deletePreset}
                disabled={!selectedPreset}
              >
                Удалить
              </button>
            </div>
            <div className="preset-row">
              <input
                placeholder="Название нового пресета"
                value={presetName}
                onChange={(event) => setPresetName(event.target.value)}
              />
              <button
                className="ghost-btn"
                onClick={savePreset}
                disabled={!presetName.trim()}
              >
                Сохранить пресет
              </button>
            </div>

            <div className="settings-save">
              <button className="primary-btn" onClick={saveSettings}>
                Сохранить настройки
              </button>
              {settingsSaved && <span className="saved-note">Сохранено</span>}
            </div>
            <p className="settings-note">
              Профиль — {settingsPath}. Хранилище ключей — {vault}.
            </p>
            {settingsError && <p className="settings-error">{settingsError}</p>}

            {account.enabled ? <>
              <h2>Voicer · {account.id}</h2>
              <p>Осталось {Math.floor(account.seconds / 60)} мин {account.seconds % 60} с аудио и {account.answers} ответов</p>
              <p className="settings-note">До {new Date(account.expires * 1000).toLocaleString()}. Предварительная расшифровка тоже расходует секунды.</p>
              <button className="ghost-btn" disabled={cloudBusy || reading} onClick={() => void accountAction('check')}>Обновить</button>
              <button className="ghost-btn" disabled={cloudBusy || reading} onClick={() => void accountAction('logout')}>Выйти и отвязать устройство</button>
              {cloudError && <p className="settings-error">{cloudError}</p>}
            </> : <>
            <h2>LLM</h2>
            <ProviderFields settings={providerSettings}/>

            <section className="permission-card">
              <div className="permission-head">
                <span className={`status-dot ${llmStatus?.keyPresent ? 'is-live' : ''}`}/>
                <span className="permission-title">Ключ LLM</span>
                <span
                  className={`permission-state ${
                    llmStatus?.keyPresent ? 'is-granted' : llmStatus ? 'is-denied' : ''
                  }`}
                >
                  {llmStatus === null
                    ? 'проверка…'
                    : llmStatus.keyPresent
                      ? 'ключ найден'
                      : 'нет ключа'}
                </span>
              </div>
              {provider ? (
                <>
                  <p className="settings-note">
                    {provider}: {keySourceText(selectedKeyStatus)}
                  </p>
                  <div className="key-row">
                    <input
                      type="password"
                      autoComplete="off"
                      placeholder={`Ключ ${provider}`}
                      value={llmDraft}
                      onChange={(event) => setLlmDraft(event.target.value)}
                    />
                    <button
                      className="ghost-btn"
                      onClick={() => saveKey(provider)}
                      disabled={keyBusy !== '' || !llmDraft.trim()}
                    >
                      Сохранить
                    </button>
                    <button
                      className="ghost-btn"
                      onClick={() => deleteKey(provider)}
                      disabled={keyBusy !== '' || !selectedKeyStatus?.present}
                    >
                      Удалить
                    </button>
                  </div>
                </>
              ) : (
                <p className="settings-note">
                  {llmStatus?.keyPresent
                    ? `Автовыбор: ${llmStatus.provider || 'openai'} / ${
                        llmStatus.model || 'модель по умолчанию'
                      }. Выбери провайдера, чтобы сохранить ключ вручную.`
                    : llmStatus?.message ||
                      'Ключ не найден. Выбери провайдера и сохрани ключ.'}
                </p>
              )}
              <p className="settings-note">
                Для Gemini flash/lite thinking отключён, иначе короткий ответ обрезается.
              </p>
            </section>

            <h2>Deepgram</h2>
            <section className="permission-card">
              <div className="permission-head">
                <span className={`status-dot ${deepgramKey ? 'is-live' : ''}`}/>
                <span className="permission-title">Ключ STT</span>
                <span
                  className={`permission-state ${
                    deepgramKey ? 'is-granted' : deepgramKey === false ? 'is-denied' : ''
                  }`}
                >
                  {deepgramKey === null
                    ? 'проверка…'
                    : deepgramKey
                      ? 'ключ найден'
                      : 'нет ключа'}
                </span>
              </div>
              <p className="settings-note">
                Источник: {keySourceText(keysStatus?.deepgram)}
              </p>
              <div className="key-row">
                <input
                  type="password"
                  autoComplete="off"
                  placeholder="Ключ Deepgram"
                  value={deepgramDraft}
                  onChange={(event) => setDeepgramDraft(event.target.value)}
                />
                <button
                  className="ghost-btn"
                  onClick={() => saveKey('deepgram')}
                  disabled={keyBusy !== '' || !deepgramDraft.trim()}
                >
                  Сохранить
                </button>
                <button
                  className="ghost-btn"
                  onClick={() => deleteKey('deepgram')}
                  disabled={keyBusy !== '' || !keysStatus?.deepgram?.present}
                >
                  Удалить
                </button>
                <button className="ghost-btn" onClick={refreshSTT}>
                  Проверить
                </button>
              </div>
              <p className="settings-note">
                {sttState && sttState !== 'stopped'
                  ? `Статус: ${sttStateLabels[sttState] ?? sttState}${
                      sttMessage ? ` — ${sttMessage}` : ''
                    }`
                  : 'Ключ хранится в системе. Переменная DEEPGRAM_API_KEY тоже работает.'}
              </p>
            </section>

            {keyMessage && <p className="settings-note">{keyMessage}</p>}

            </>}
            <h2>Доступ к звуку</h2>
            {windows ? (
              <p className="settings-note">WASAPI захватывает звук устройства вывода Windows по умолчанию. После смены устройства перезапусти прослушивание. Микрофон не используется.</p>
            ) : (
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
            )}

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
