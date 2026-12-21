// @vitest-environment jsdom
import {expect, it} from 'vitest'
import {zipSync, strToU8} from 'fflate'
import {extract} from './documents'

function file(name: string, data: Uint8Array) {
  return {name, size: data.length, arrayBuffer: async () => data.buffer} as File
}
it('reads UTF-8 and preserves paragraphs', async () => {
  expect((await extract(file('test.MD', strToU8('Привет\r\nмир')))).text).toBe('Привет\nмир')
})
it('extracts text runs but ignores embedded files and unrelated XML', async () => {
  const zip = zipSync({'word/document.xml': strToU8('<w:document xmlns:w="urn:word"><w:p><w:t>При</w:t><w:t>вет</w:t></w:p><w:p><w:t>мир</w:t></w:p></w:document>'), 'word/footer.xml': strToU8('do not include')})
  expect((await extract(file('notes.docx',zip))).text).toBe('Привет\nмир')
})
it('rejects invalid input', async () => {
  for (const [name,text] of [['image.png','file'],['empty.txt',' '],['bad.docx','invalid'],['large.txt','a'.repeat(100001)]]) {
    await expect(extract(file(name,strToU8(text)))).rejects.toThrow()
  }
})
