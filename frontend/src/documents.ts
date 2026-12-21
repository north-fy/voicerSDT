import {unzipSync} from 'fflate'

export type Attachment = {name: string, text: string}
export const formats = '.pdf,.docx,.txt,.md,.csv,.json,.log,.ts,.js,.py,.go,.sql'
const limit = 100_000

function docx(bytes: Uint8Array) {
  const part = 'word/document.xml'
  const xml = unzipSync(bytes, {filter: entry => {
    if (entry.name !== part) return false
    if (entry.originalSize > 8_000_000) throw Error('Слишком большой DOCX')
    return true
  }})[part]
  if (!xml) throw Error('Нет текста DOCX')
  const raw = new TextDecoder().decode(xml)
  if (/<!DOCTYPE/i.test(raw)) throw Error('Недопустимый XML')
  const doc = new DOMParser().parseFromString(raw, 'application/xml')
  if (doc.querySelector('parsererror')) throw Error('Повреждённый DOCX')
  return Array.from(doc.getElementsByTagNameNS('*', 'p'), p =>
    Array.from(p.getElementsByTagNameNS('*', 't'), t => t.textContent).join('')
  ).join('\n')
}

async function pdf(bytes: Uint8Array) {
  const lib = await import('pdfjs-dist')
  const worker = await import('pdfjs-dist/build/pdf.worker.min.mjs?url')
  lib.GlobalWorkerOptions.workerSrc = worker.default
  const task = lib.getDocument({data: bytes, useWorkerFetch: false})
  try {
    const doc = await task.promise
    if (doc.numPages > 100) throw Error('Максимум 100 страниц PDF')
    let text = ''
    for (let i = 1; i <= doc.numPages; i++) {
      const page = await doc.getPage(i)
      const content = await page.getTextContent()
      for (const item of content.items) {
        if ('str' in item) text += item.str + (item.hasEOL ? '\n' : ' ')
      }
      text += '\n'
      page.cleanup()
      if (text.length > limit * 2) throw Error('Сократите PDF до 100 000 знаков')
    }
    return text
  } finally {
    await task.destroy()
  }
}

export async function extract(file: File): Promise<Attachment> {
  const ext = file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
  if (!formats.split(',').includes(ext)) throw Error('Формат не поддерживается')
  if (file.name.length > 160) throw Error('Сократите имя файла')
  if (file.size > 10 * 1024 * 1024) throw Error('Размер больше 10 МБ')
  const bytes = new Uint8Array(await file.arrayBuffer())
  let raw: string
  try {
    raw = ext === '.pdf' ? await pdf(bytes) : ext === '.docx' ? docx(bytes)
      : new TextDecoder('utf-8', {fatal: true}).decode(bytes)
  } catch (e) {
    if (e instanceof Error && /страниц|Сократите|Слишком/.test(e.message)) throw e
    throw Error('Не удалось прочитать файл. Проверьте формат, пароль или кодировку UTF-8.')
  }
  const text = raw.replace(/\r\n?/g, '\n').trim()
  if (!text || text.includes('\0')) throw Error('Нет доступного текста. Для сканов требуется распознавание.')
  if (text.length > limit) throw Error('Сократите файл до 100 000 знаков')
  return {name: file.name, text}
}
