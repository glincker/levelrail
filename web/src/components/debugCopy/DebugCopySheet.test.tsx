import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import en from '../../locales/en/debugCopy.json'
import { terminalSocketUrl } from '../../lib/terminalSocket'
import { DebugCopySheet } from './DebugCopySheet'

vi.mock('../AppTerminal', () => ({
  AppTerminal: ({
    debugCopyId,
    description,
  }: {
    debugCopyId?: string
    description?: string
  }) => (
    <div>
      <p>{description}</p>
      <div>shell in {debugCopyId}</div>
    </div>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['debugCopy'],
  resources: { en: { debugCopy: en } },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('starts a copy of the failed deploy and opens its shell', async () => {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      Response.json(
        init?.method === 'POST'
          ? {
              id: 'dbg1',
              app: 'web',
              image: 'web:2',
              running: true,
              created_at: '2026-01-01T00:00:00Z',
              expires_at: '2026-01-01T00:30:00Z',
              original_command: ['node', "it's here.js"],
            }
          : [],
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DebugCopySheet appName="web" deployId="dep_1" onClose={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: en.start }))
  await waitFor(() => {
    expect(screen.getByText('shell in dbg1')).toBeInTheDocument()
  })
  expect(screen.getByText(`node 'it'\\''s here.js'`)).toBeInTheDocument()
  expect(screen.getByText(en.terminal)).toBeInTheDocument()
  expect(screen.getByText(/^Will be removed at /)).toBeInTheDocument()
  const post = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')
  expect(post?.[1]?.body).toBe('{"deploy_id":"dep_1"}')
})

it('names the copy in the terminal address', () => {
  const location = { protocol: 'https:', host: 'x.test' }
  expect(terminalSocketUrl('web', { rows: 1, cols: 2 }, location, 'dbg1')).toBe(
    'wss://x.test/api/v1/apps/web/terminal?rows=1&cols=2&debug_copy=dbg1',
  )
})
