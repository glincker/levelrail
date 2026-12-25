import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deploys from '../../locales/en/deploys.json'
import sleepHistory from '../../locales/en/sleepHistory.json'
import type { AppSleep } from '../../queries/appSleep'
import { createTestQueryClient } from '@/test/testQueryClient'
import { SleepOverviewRow } from './SleepOverviewRow'
import { quietPeriod, sleepPageState } from './sleepSummary'
import { suggestedMinutes } from './useSleepCta'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/sleep">{children}</a>
  ),
}))
vi.mock('../../queries/staticSites', () => ({ useIsStaticSite: () => false }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['sleepHistory', 'deploys'],
  resources: { en: { sleepHistory, deploys } },
  interpolation: { escapeValue: false },
})

const none = {
  asleep_seconds: 0,
  measured_seconds: 0,
  memory_gib_hours: null,
  cpu_core_hours: null,
}

const off = {
  enabled: false,
  sleeping: false,
  eligible: true,
  blockers: [],
  warnings: [],
  settings: { idle_minutes: 0 },
  savings_7d: none,
  savings_30d: none,
  idle_limits: { min_minutes: 5, max_minutes: 60, default_minutes: 15 },
} as unknown as AppSleep

function stub(sleep: AppSleep) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const body = url.includes('include=suggestion')
      ? {
          ...sleep,
          suggestion: {
            window_seconds: 21600,
            memory_bytes: 268435456,
            idle_minutes: 20,
          },
        }
      : sleep
    void init
    return Promise.resolve(new Response(JSON.stringify(body)))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderRow() {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <SleepOverviewRow appName="web" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('sleep on the app overview', () => {
  it('stays visible while off and turns on at the suggested minutes', async () => {
    const fetchMock = stub(off)
    renderRow()
    const button = await screen.findByRole('button', {
      name: 'Turn on at 20 min',
    })
    expect(screen.getByText(/No requests for 6 hours/)).toBeInTheDocument()
    await userEvent.click(button)
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          ([, init]) =>
            init?.method === 'PUT' && init.body === '{"idle_minutes":20}',
        ),
      ).toBe(true),
    )
  })

  it('offers wake and states only measured savings while asleep', async () => {
    stub({
      ...off,
      enabled: true,
      sleeping: true,
      savings_7d: { ...none, asleep_seconds: 3600 },
    })
    renderRow()
    expect(
      await screen.findByRole('button', { name: 'Wake now' }),
    ).toBeEnabled()
    expect(screen.getByText(/Unknown \(asleep/)).toBeInTheDocument()
  })

  it('says why a held app cannot wake and blocks the button', async () => {
    stub({
      ...off,
      enabled: true,
      sleeping: true,
      wake_hold: { code: 'changes_pending', detail: 'server text' },
    })
    renderRow()
    expect(
      await screen.findByRole('button', { name: 'Wake now' }),
    ).toBeDisabled()
    expect(
      screen.getByText(/Ask an administrator to start it/),
    ).toBeInTheDocument()
  })

  it('offers no action while blocked', async () => {
    stub({
      ...off,
      eligible: false,
      blockers: [{ code: 'x', title: 'Pinned port', detail: '' }],
    })
    renderRow()
    expect(
      await screen.findByText('Fix this first: Pinned port'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('keeps suggestions inside the server limits', () => {
    const s = { window_seconds: 1, memory_bytes: 1, idle_minutes: 500 }
    expect(suggestedMinutes(off, s)).toBe(60)
    expect(suggestedMinutes(off, null)).toBe(15)
    expect(sleepPageState(off)).toBe('off')
    expect(quietPeriod(90000)).toEqual({ unit: 'day', count: 1 })
  })
})
