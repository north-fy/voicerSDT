// @vitest-environment jsdom
import {afterEach, expect, it} from 'vitest'
import {act, cleanup, fireEvent, render, renderHook, screen} from '@testing-library/react'
import {ProviderFields, useProviderSettings} from './ProviderFields'

afterEach(cleanup)

function Form() {
  const settings = useProviderSettings()
  return <ProviderFields settings={settings}/>
}

it('keeps endpoint and model scoped to the selected provider', () => {
  render(<Form/>)
  const provider = screen.getByRole('combobox')
  const url = screen.getByLabelText<HTMLInputElement>('Base URL')
  const model = screen.getByLabelText<HTMLInputElement>('Модель')
  expect(url.disabled).toBe(true)
  expect(model.disabled).toBe(true)
  fireEvent.change(provider, {target: {value: 'openai'}})
  fireEvent.change(url, {target: {value: 'https://gateway.test'}})
  fireEvent.change(model, {target: {value: 'custom'}})
  fireEvent.change(provider, {target: {value: 'gemini'}})
  expect(url.value).toBe('')
  expect(model.value).toBe('')
  fireEvent.change(provider, {target: {value: 'openai'}})
  expect(url.value).toBe('https://gateway.test')
  expect(model.value).toBe('custom')
})

it('restores saved profiles without carrying over the key draft', () => {
  const {result} = renderHook(useProviderSettings)
  act(() => result.current.loadProvider({
    provider: 'gemini', model: 'flash', baseUrl: '',
    profiles: {openai: {model: 'custom', baseUrl: 'https://gateway.test'}},
  }))
  act(() => result.current.setLlmDraft('draft'))
  act(() => result.current.selectProvider('openai'))
  expect(result.current.llmDraft).toBe('')
  expect(result.current.model).toBe('custom')
})
