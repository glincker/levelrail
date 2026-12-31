import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import updatesEn from '../../../locales/en/updates.json'
import { toast } from '@/components/ui/toast'
import { AutoUpdatesCard } from './AutoUpdatesCard'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['updates'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn } },
  interpolation: { escapeValue: false },
})

const policy = {
  mode: 'patch',
  effective: 'patch',
  window_cron: '0 2 * * *',
  window_duration_minutes: 180,
  timezone: 'UTC',
  min_release_age_days: 0,
  notify_channel_ids: [],
  paused: false,
  server_timezone: 'UTC',
  next_window: null,
}
const settings = {
  channel: 'stable',
  auto_update_enabled: true,
  offered_channels: ['stable'],
}

let upgradeStatus: Record<string, unknown> = {}

function mockFetch(initial: typeof policy) {
  const puts: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('/updates/auto')) {
        if (init?.method === 'PUT') {
          const body = JSON.parse(init.body as string) as typeof policy
          puts.push(body)
          return Promise.resolve(Response.json({ ...initial, ...body }))
        }
        return Promise.resolve(Response.json(initial))
      }
      if (url.endsWith('/self-upgrade/status')) {
        return Promise.resolve(Response.json(upgradeStatus))
      }
      if (url.endsWith('/api/v1/updates')) {
        return Promise.resolve(Response.json({}))
      }
      return Promise.resolve(Response.json(settings))
    }),
  )
  return puts
}

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <AutoUpdatesCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  upgradeStatus = {}
})

describe('AutoUpdatesCard', () => {
  it('states the night window in plain words and hides the schedule when off', async () => {
    mockFetch({ ...policy, mode: 'off' })
    renderCard()
    expect(await screen.findByText(/never installed on their own/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: /Schedule/ })).toBeNull()
  })

  it('saves the master switch immediately', async () => {
    const puts = mockFetch(policy)
    renderCard()
    expect(
      await screen.findByText(/02:00 to 05:00 UTC, every night/),
    ).toBeTruthy()
    fireEvent.click(screen.getByRole('switch', { name: 'Automatic updates' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect((puts[0] as { mode: string }).mode).toBe('off')
  })

  it('rejects an invalid time zone and keeps save disabled', async () => {
    mockFetch(policy)
    renderCard()
    fireEvent.click(await screen.findByRole('button', { name: /Schedule/ }))
    const zone = await screen.findByLabelText('Time zone')
    fireEvent.change(zone, { target: { value: 'Mars/Base' } })
    expect(screen.getByRole('alert').textContent).toContain('valid time zone')
    expect(
      screen.getByRole('button', { name: 'Save schedule' }),
    ).toHaveProperty('disabled', true)
  })

  it('links a host blocker to the checklist without repeating the reason', async () => {
    upgradeStatus = {
      install: {
        kind: 'service',
        blocker: 'not_root',
        reason: 'not root',
        manual_command: 'sudo acme self-upgrade',
      },
    }
    mockFetch({
      ...policy,
      status: {
        state: 'blocked',
        reason: 'the control plane does not run as root on this host',
        can_apply: false,
        check_failures: 0,
      },
    } as unknown as typeof policy)
    renderCard()
    const chip = await screen.findByRole('button', { name: '1 thing to fix' })
    expect(screen.queryByText(/does not run as root/)).toBeNull()
    fireEvent.click(chip)
    expect(
      await screen.findByText('The server is not running as root'),
    ).toBeTruthy()
  })

  it('says why updates are held when the checklist has no answer', async () => {
    mockFetch({
      ...policy,
      status: {
        state: 'blocked',
        reason: 'no control plane backup is configured',
        can_apply: false,
        check_failures: 0,
      },
    } as unknown as typeof policy)
    renderCard()
    expect(await screen.findByText('Blocked')).toBeTruthy()
    expect(screen.getByText(/no control plane backup/)).toBeTruthy()
  })

  it('shows failing release checks with the failure count', async () => {
    mockFetch({
      ...policy,
      status: {
        state: 'degraded',
        reason: 'dial tcp: timeout',
        can_apply: true,
        check_failures: 3,
        next_check_at: '2026-11-20T12:00:00Z',
      },
    } as unknown as typeof policy)
    renderCard()
    expect(await screen.findByText('Degraded')).toBeTruthy()
    expect(screen.getByText(/dial tcp: timeout/)).toBeTruthy()
    expect(screen.getByText('3')).toBeTruthy()
  })

  it.each(['switch', 'schedule'])(
    'reports a failed settings write from the %s without claiming success',
    async (from) => {
      const add = vi.spyOn(toast, 'add')
      const off = { ...settings, auto_update_enabled: false }
      vi.stubGlobal(
        'fetch',
        vi.fn((url: string, init?: RequestInit) => {
          if (url.includes('/updates/auto')) {
            const mode = from === 'switch' ? 'off' : 'patch'
            return Promise.resolve(Response.json({ ...policy, mode }))
          }
          if (url.endsWith('/updates/settings')) {
            return Promise.resolve(
              init?.method === 'PUT'
                ? Response.json({ error: 'settings broke' }, { status: 500 })
                : Response.json({
                    ...off,
                    offered_channels: ['stable', 'beta'],
                  }),
            )
          }
          return Promise.resolve(Response.json({}))
        }),
      )
      renderCard()
      if (from === 'switch') {
        fireEvent.click(
          await screen.findByRole('switch', { name: 'Automatic updates' }),
        )
      } else {
        fireEvent.click(await screen.findByRole('button', { name: /Schedule/ }))
        const user = userEvent.setup()
        await user.click(screen.getByRole('combobox', { name: /channel/i }))
        await user.click(await screen.findByRole('option', { name: /beta/i }))
        fireEvent.click(screen.getByRole('button', { name: 'Save schedule' }))
      }
      await waitFor(() =>
        expect(add).toHaveBeenCalledWith({
          title: 'Could not save: settings broke',
          type: 'error',
        }),
      )
      expect(add).toHaveBeenCalledTimes(1)
      add.mockRestore()
    },
  )
})
