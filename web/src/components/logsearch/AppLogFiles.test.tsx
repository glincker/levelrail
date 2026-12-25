import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import AppLogFiles from './AppLogFiles'
import en from '../../locales/en/observability.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['observability'],
  resources: { en: { observability: en } },
  interpolation: { escapeValue: false },
})

function mount() {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <AppLogFiles appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('opens a found file and shows the server refusal', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.endsWith('/log-files')) {
        return Promise.resolve(
          Response.json({
            searchable: true,
            files: [{ path: '/app/a.log', size: 4, modified: '' }],
          }),
        )
      }
      return Promise.resolve(
        url.includes('proc')
          ? Response.json({ error: 'cannot be read' }, { status: 403 })
          : Response.json({ path: '/app/a.log', size: 4, lines: ['boom'] }),
      )
    }),
  )
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: '/app/a.log' }))
  expect(await screen.findByText('boom')).toBeInTheDocument()
  const input = screen.getByRole('textbox')
  await user.clear(input)
  await user.type(input, '/proc/1/environ')
  await user.click(screen.getByRole('button', { name: en.logFiles.show }))
  expect(await screen.findByText(/cannot be read/)).toBeInTheDocument()
})

it('polls a followed file every few seconds, not every second', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  let polls = 0
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.endsWith('/log-files')) {
        return Promise.resolve(Response.json({ searchable: true, files: [] }))
      }
      polls += 1
      return Promise.resolve(
        Response.json({ path: '/app/a.log', size: 4, lines: ['boom'] }),
      )
    }),
  )
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  mount()
  await user.type(screen.getByRole('textbox'), '/app/a.log')
  await user.click(screen.getByRole('button', { name: en.logFiles.show }))
  await screen.findByText('boom')
  await user.click(screen.getByRole('button', { name: en.logFiles.follow }))
  const before = polls
  await vi.advanceTimersByTimeAsync(2500)
  expect(polls).toBe(before)
  await vi.advanceTimersByTimeAsync(2500)
  expect(polls).toBe(before + 1)
})
