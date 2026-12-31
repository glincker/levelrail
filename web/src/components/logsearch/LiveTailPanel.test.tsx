import { act } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import LiveTailPanel from './LiveTailPanel'
import en from '../../locales/en/liveTail.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const appList = vi.hoisted(() => ({ value: {} }))
vi.mock('../../queries/apps', () => ({
  useAppListOptional: () => appList.value,
}))
const loaded = {
  data: ['a1', 'a2', 'a3', 'a4', 'a5'].map((name) => ({ name })),
}
appList.value = loaded

class StubEventSource {
  static CLOSED = 2
  static all: StubEventSource[] = []
  readyState = 1
  closed = false
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: ((e: { data: string }) => void) | null = null
  url: string
  constructor(url: string) {
    this.url = url
    StubEventSource.all.push(this)
  }
  close() {
    this.closed = true
  }
}

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['liveTail'],
  resources: { en: { liveTail: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('merges bounded streams, filters, pauses and closes a removed app', async () => {
  vi.stubGlobal('EventSource', StubEventSource)
  const user = userEvent.setup()
  render(
    <I18nextProvider i18n={i18n}>
      <LiveTailPanel />
    </I18nextProvider>,
  )
  const picker = screen.getByRole('combobox')
  for (const app of ['a1', 'a2', 'a3', 'a4']) {
    await user.selectOptions(picker, app)
  }
  expect(StubEventSource.all.map((s) => s.url.split('/')[4])).toEqual([
    'a1',
    'a2',
    'a3',
    'a4',
  ])
  expect(picker).toBeDisabled()

  const [one, two] = StubEventSource.all as [StubEventSource, StubEventSource]
  const send = (s: StubEventSource, line: string, at: string) => {
    act(() => s.onmessage?.({ data: JSON.stringify({ line, at }) }))
  }
  send(two, 'second', '2026-01-01T00:00:02Z')
  send(one, 'first', '2026-01-01T00:00:01Z')
  await screen.findByText('first')
  expect(screen.getByRole('log').textContent).toMatch(/first.*second/)

  // A reconnect replays known lines; they must not show twice.
  act(() => one.onopen?.())
  send(one, 'first', '2026-01-01T00:00:01Z')
  send(one, 'third', '2026-01-01T00:00:03Z')
  await screen.findByText('third')
  expect(screen.getAllByText('first')).toHaveLength(1)

  await user.click(screen.getByRole('button', { name: 'Pause' }))
  send(two, 'later', '2026-01-01T00:00:04Z')
  await user.click(
    await screen.findByRole('button', { name: 'Resume (1 new)' }),
  )
  expect(screen.getByText('later')).toBeInTheDocument()

  await user.type(screen.getByRole('textbox'), 'THIRD')
  expect(screen.queryByText('first')).toBeNull()
  expect(screen.getByText('third')).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Stop following a1' }))
  expect(one.closed).toBe(true)
  expect(screen.queryByText('third')).toBeNull()
})

it('offers a retry when the app list failed', async () => {
  const refetch = vi.fn()
  appList.value = {
    isError: true,
    error: new Error('list is down'),
    refetch,
  }
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <LiveTailPanel />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  expect(screen.getByText(/list is down/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: /retry|try again/i }))
  expect(refetch).toHaveBeenCalled()
  appList.value = loaded
})
