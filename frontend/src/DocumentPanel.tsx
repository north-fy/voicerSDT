import {useRef} from 'react'
import {formats, type Attachment} from './documents'

type Props = {
  files: Attachment[]
  busy: boolean
  error: string
  change: (files: Attachment[], add?: File[]) => void
  analyze: () => void
}

export function DocumentPanel({files, busy, error, change, analyze}: Props) {
  const picker = useRef<HTMLInputElement>(null)
  return <section className="document-panel">
    <div className="document-row">
      <h2>Файлы · {files.length}/5</h2>
      <input hidden ref={picker} type="file" multiple accept={formats} onChange={event => {
        const batch = Array.from(event.target.files ?? [])
        event.target.value = ''
        if (batch.length) change(files, batch)
      }}/>
      <button className="ghost-btn" disabled={busy || files.length >= 5}
              onClick={() => picker.current?.click()}>{busy ? 'Читаю…' : '+ Добавить файлы'}</button>
    </div>
    <p className="settings-note">PDF с текстом, DOCX, TXT, MD, CSV, JSON и код. До 10 МБ и 100 000 знаков на файл.</p>
    {files.map((f, index) => <div className="document-row" key={f.name}>
      <details>
        <summary>{f.name} · {f.text.length.toLocaleString('ru')} зн.</summary>
        <pre>{f.text}</pre>
      </details>
      <button className="icon-btn" disabled={busy} aria-label={'Удалить ' + f.name}
              onClick={() => change(files.filter((_, i) => i !== index))}>×</button>
    </div>)}
    {error && <p className="settings-error" role="alert">{error}</p>}
    <p className="settings-note">Файлы действуют до выхода из приложения. При каждом ответе модель получает текст или подходящие фрагменты длинных документов.</p>
    {files.length > 0 && <div className="document-row">
      <button className="primary-btn" disabled={busy} onClick={analyze}>Проанализировать</button>
      <button className="ghost-btn" disabled={busy} onClick={() => change([])}>Убрать все</button>
    </div>}
  </section>
}
