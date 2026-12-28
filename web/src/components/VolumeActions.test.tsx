import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { VolumeActions } from './VolumeActions'
import appFilesEn from '../locales/en/appFiles.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appFiles'],
  defaultNS: 'appFiles',
  resources: { en: { appFiles: appFilesEn } },
  interpolation: { escapeValue: false },
})

describe('VolumeActions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('blocks the wipe on a running app, then stops, wipes and starts it', async () => {
    let suspended = false
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : String(input)
        const method = init?.method ?? 'GET'
        if (method !== 'GET') calls.push(url)
        if (url.endsWith('/stop')) suspended = true
        if (url.endsWith('/start')) suspended = false
        return Promise.resolve(Response.json({ name: 'web', suspended }))
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <VolumeActions app="web" volume="data" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Wipe' }))
    const stop = await screen.findByRole('button', { name: 'Stop app' })
    await user.type(screen.getByRole('textbox'), 'data')
    const confirm = screen
      .getAllByRole('button', { name: 'Wipe' })
      .find((b) => b.closest('[role="dialog"]'))
    expect(confirm).toBeDisabled()
    await user.click(stop)
    await waitFor(() => expect(confirm).toBeEnabled())
    await user.click(confirm as HTMLElement)
    await user.click(await screen.findByRole('button', { name: 'Start app' }))
    await waitFor(() => expect(calls.at(-1)).toMatch(/\/start$/))
  })

  it('keeps the wipe button disabled until the exact name is typed', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <VolumeActions app="web" volume="data" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Wipe' }))
    const confirm = screen
      .getAllByRole('button', { name: 'Wipe' })
      .find((b) => b.closest('[role="dialog"]'))
    expect(confirm).toBeDefined()
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'dat')
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'a')
    expect(confirm).toBeEnabled()
  })
})
