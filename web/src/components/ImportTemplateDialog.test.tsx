import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { createInstance } from 'i18next'
import templates from '../locales/en/templates.json'
import common from '../locales/en/common.json'
import { ImportTemplateDialog } from './ImportTemplateDialog'
import { oversizedFile, unreadableFile } from '../test/badFiles'

function setup() {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(JSON.stringify({ id: 'my-app', name: 'My App' }), {
      status: 201,
    }),
  )
  vi.stubGlobal('fetch', fetchMock)
  const i18n = createInstance()
  void i18n.use(initReactI18next).init({
    lng: 'en',
    resources: { en: { templates, common } },
    defaultNS: 'templates',
  })
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <ImportTemplateDialog />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return fetchMock
}

describe('ImportTemplateDialog', () => {
  it('derives the id from the name and posts the compose body', async () => {
    const user = userEvent.setup()
    const fetchMock = setup()
    await user.click(screen.getByRole('button', { name: /import compose/i }))
    await user.type(screen.getByLabelText(/^name$/i), 'My App')
    await user.type(screen.getByLabelText(/^compose file$/i), 'services:')
    await user.click(screen.getByRole('button', { name: /import template/i }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/templates/custom')
    expect(JSON.parse(init.body as string)).toMatchObject({
      id: 'my-app',
      name: 'My App',
    })
  })

  it('keeps typed input when the dialog is closed and reopened', async () => {
    const user = userEvent.setup()
    setup()
    await user.click(screen.getByRole('button', { name: /import compose/i }))
    await user.type(screen.getByLabelText(/^compose file$/i), 'services:')
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: /import compose/i }))
    const box = await screen.findByLabelText(/^compose file$/i)
    expect((box as HTMLTextAreaElement).value).toBe('services:')
  })

  it('keeps the compose text and says why a file was not loaded', async () => {
    const user = userEvent.setup()
    setup()
    await user.click(screen.getByRole('button', { name: /import compose/i }))
    const box = screen.getByLabelText(/^compose file$/i)
    await user.type(box, 'services:')
    for (const [file, message] of [
      [oversizedFile('big.yml'), /larger than|too large/i],
      [unreadableFile('gone.yml'), 'gone.yml could not be read.'],
    ] as const) {
      fireEvent.change(screen.getByLabelText('Load a compose file'), {
        target: { files: [file] },
      })
      await screen.findByText(message)
      expect(box).toHaveValue('services:')
    }
  })

  it('blocks a lower-case variable name', async () => {
    const user = userEvent.setup()
    const fetchMock = setup()
    await user.click(screen.getByRole('button', { name: /import compose/i }))
    await user.type(screen.getByLabelText(/^name$/i), 'App')
    await user.type(screen.getByLabelText(/^compose file$/i), 'services:')
    await user.type(screen.getByLabelText(/variables/i), 'db_pass')
    await user.click(screen.getByRole('button', { name: /import template/i }))
    expect(await screen.findByText(/UPPER_CASE/)).toBeTruthy()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
