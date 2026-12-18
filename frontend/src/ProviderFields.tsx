import {useState} from 'react'

type Options = {model: string; baseUrl: string}
type Profiles = Record<string, Options | undefined>
const empty = {model: '', baseUrl: ''}

export function useProviderSettings() {
  const [provider, setProvider] = useState('')
  const [profiles, setProfiles] = useState<Profiles>({})
  const [llmDraft, setLlmDraft] = useState('')
  const options = profiles[provider] ?? empty

  function selectProvider(next: string) {
    setProvider(next)
    setLlmDraft('')
  }

  function loadProvider(cfg: Options & {provider: string; profiles?: Profiles | null}) {
    selectProvider(cfg.provider)
    setProfiles(cfg.provider ? {...cfg.profiles, [cfg.provider]: {model: cfg.model, baseUrl: cfg.baseUrl}} : cfg.profiles ?? {})
  }

  function change(patch: Partial<Options>) {
    setProfiles(prev => ({...prev, [provider]: {...(prev[provider] ?? empty), ...patch}}))
  }

  return {provider, model: options.model, baseUrl: options.baseUrl, llmDraft, setLlmDraft,
    loadProvider, selectProvider, change}
}

export function ProviderFields({settings}: {settings: ReturnType<typeof useProviderSettings>}) {
  const {provider, model, baseUrl, selectProvider, change} = settings
  return (
    <>
      <label>
        Провайдер
        <select value={provider} onChange={(event) => selectProvider(event.target.value)}>
          <option value="">авто — по найденному ключу</option>
          <option value="openai">OpenAI / совместимый</option>
          <option value="anthropic">Anthropic</option>
          <option value="gemini">Gemini</option>
        </select>
      </label>
      <div className="settings-grid">
        <label>
          Модель
          <input disabled={!provider}
            placeholder="по умолчанию"
            value={model}
            onChange={(event) => change({model: event.target.value})}
          />
        </label>
        <label>
          Base URL
          <input disabled={!provider}
            placeholder="по умолчанию"
            value={baseUrl}
            onChange={(event) => change({baseUrl: event.target.value})}
          />
        </label>
      </div>
      {!provider && <p className="settings-note">Для своей модели или Base URL выбери провайдера.</p>}
    </>
  )
}
