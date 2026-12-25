import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import en from '../../locales/en/envEditor.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import EnvNoteDialog from './EnvNoteDialog'

const i18n = i18next.createInstance()
void i18n
  .use(initReactI18next)
  .init({ lng: 'en', resources: { en: { envEditor: en } } })

afterEach(() => {
  vi.unstubAllGlobals()
})

it('saves the note for the variable and closes', async () => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response('{"key":"API_KEY","note":"x"}')),
  )
  vi.stubGlobal('fetch', fetchMock)
  const onClose = vi.fn()
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <EnvNoteDialog app="web" envKey="API_KEY" note="" onClose={onClose} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  fireEvent.change(screen.getByLabelText(en.note.label), {
    target: { value: 'From the billing dashboard' },
  })
  fireEvent.click(screen.getByRole('button', { name: en.note.save }))
  await waitFor(() => {
    expect(onClose).toHaveBeenCalled()
  })
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/v1/apps/web/env/notes/API_KEY',
    expect.objectContaining({
      method: 'PUT',
      body: '{"note":"From the billing dashboard"}',
    }),
  )
})
