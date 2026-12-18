import type {ErrorPayload} from '../bindings/github.com/north/voicer/internal/services'

const isSTTError = (code: string) => code.startsWith('stt_')
const isLLMError = (code: string) => code.startsWith('llm_')

function errorTitle(payload: ErrorPayload): string {
  if (isSTTError(payload.code)) {
    return 'Транскрипция недоступна'
  }
  if (isLLMError(payload.code)) {
    return payload.code === 'llm_no_question' ? 'Некуда отвечать' : 'LLM недоступна'
  }
  return 'Захват звука не запустился'
}

function errorText(payload: ErrorPayload): string {
  switch (payload.code) {
    case 'screen_recording_denied':
      return 'Нет доступа к записи системного звука. Выдай Voicer разрешение Screen & System Audio Recording и перезапусти приложение.'
    case 'stt_key_missing':
      return 'Ключ Deepgram не задан. Захват звука работает, но речь не распознаётся.'
    case 'stt_auth_failed':
      return 'Deepgram отклонил ключ. Проверь его в настройках Voicer и перезапусти приложение.'
    case 'llm_key_missing':
      return 'Ключ LLM не задан. Транскрипт работает, но ответить пока некому.'
    case 'llm_auth_failed':
      return 'Провайдер LLM отклонил ключ. Проверь его в настройках Voicer и перезапусти приложение.'
    default:
      return payload.message
  }
}

function errorHint(payload: ErrorPayload): string | null {
  switch (payload.code) {
    case 'screen_recording_denied':
      return 'System Settings → Privacy & Security → Screen & System Audio Recording.'
    case 'stt_key_missing':
    case 'stt_auth_failed':
      return 'Открой настройки Voicer → Deepgram и сохрани ключ. Переменная DEEPGRAM_API_KEY тоже работает.'
    case 'llm_key_missing':
    case 'llm_auth_failed':
      return 'Открой настройки Voicer → LLM и сохрани ключ провайдера. .env.local тоже работает.'
    default:
      return null
  }
}

type Props = {
  audioError: ErrorPayload
  sessionState: string
  busy: boolean
  openAudioSettings: () => void
  toggleListening: () => void
  dismiss: () => void
}

export function ErrorBanner({audioError, sessionState, busy, openAudioSettings, toggleListening, dismiss}: Props) {
  return (
    <div className="error-banner">
      <div className="error-body">
        <strong>{errorTitle(audioError)}</strong>
        <p>{errorText(audioError)}</p>
        {errorHint(audioError) && (
          <p className="error-hint">{errorHint(audioError)}</p>
        )}
      </div>
      <div className="error-actions">
        {audioError.code === 'screen_recording_denied' && (
          <button className="ghost-btn" onClick={openAudioSettings}>
            Настройки macOS
          </button>
        )}
        {sessionState !== 'listening' && !isLLMError(audioError.code) && (
          <button className="primary-btn" onClick={toggleListening} disabled={busy}>
            {busy ? 'Запуск…' : 'Повторить'}
          </button>
        )}
        <button className="icon-btn" title="Закрыть" onClick={dismiss}>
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
