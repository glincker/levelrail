import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import dashboardEn from '../../locales/en/dashboard.json'
import onboardingEn from '../../locales/en/onboarding.json'
import updatesEn from '../../locales/en/updates.json'
import { resetDismissedForTests } from '../../lib/updateDismiss'
import { createTestQueryClient } from '@/test/testQueryClient'
import { toast } from '@/components/ui/toast'
import { DashboardNotices } from './DashboardNotices'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard', 'onboarding', 'updates'],
  defaultNS: 'dashboard',
  resources: {
    en: {
      dashboard: dashboardEn,
      onboarding: onboardingEn,
      updates: updatesEn,
    },
  },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

interface Server {
  onboarding?: Record<string, unknown>
  notice?: boolean
  latest?: string
}

function stubApi({ onboarding, notice, latest }: Server) {
  const routes: Record<string, unknown> = {
    '/api/v1/me/onboarding': onboarding && {
      enabled: true,
      state: 'completed',
      current_step: 'done',
      flow_version: 1,
      ...onboarding,
    },
    '/api/v1/updates/auto': {
      window_cron: '0 3 * * *',
      window_duration_minutes: 60,
      notice: notice ? { text: 'x', dismiss_url: 'y' } : null,
    },
    '/api/v1/updates/settings': { channel: 'stable' },
    '/api/v1/updates': {
      current_version: '0.8.5',
      latest_version: latest ?? '0.8.5',
      update_available: Boolean(latest),
    },
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const body = routes[String(url)]
      return Promise.resolve(
        new Response(JSON.stringify(body ?? {}), { status: body ? 200 : 404 }),
      )
    }),
  )
}

function show() {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <DashboardNotices />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('DashboardNotices', () => {
  beforeEach(() => {
    window.localStorage.clear()
    resetDismissedForTests()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows one note as a row with the CLI command behind details', async () => {
    stubApi({ notice: true })
    show()
    expect(await screen.findByText('Automatic updates on')).toBeTruthy()
    expect(screen.queryByRole('button', { name: /^\d+ notices?$/ })).toBeNull()
    expect(screen.queryByText(/updates disable/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Details' }))
    expect(screen.getByText(/ updates disable$/)).toBeTruthy()
    expect(await screen.findByText('stable')).toBeTruthy()
  })

  it('collapses several notes behind a count and closes on Escape', async () => {
    stubApi({
      notice: true,
      latest: '0.8.6',
      onboarding: { restore_due: true },
    })
    show()
    const toggle = await screen.findByRole('button', { name: '3 notices' })
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    fireEvent.click(toggle)
    expect(screen.getByRole('link', { name: 'Test a restore' })).toBeTruthy()
    fireEvent.keyDown(toggle, { key: 'Escape' })
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
  })

  it('remembers a dismissed restore nudge', async () => {
    stubApi({ onboarding: { restore_due: true } })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByRole('region')).toBeNull()
    expect(
      window.localStorage.getItem('dashboard.restoreDue.dismissed.v1'),
    ).toBe('1')
  })

  it('offers to continue a setup in progress', async () => {
    stubApi({ onboarding: { state: 'in_progress', current_step: 'profile' } })
    show()
    expect(await screen.findByText('You stopped at step 1 of 3.')).toBeTruthy()
  })

  it('leaves an older account to its own card, and says nothing once that is closed', async () => {
    for (const card of ['whats_new', '']) {
      stubApi({ notice: true, onboarding: { state: 'in_progress', card } })
      const view = show()
      await screen.findByText('Automatic updates on')
      await waitFor(() =>
        expect(fetch).toHaveBeenCalledWith(
          '/api/v1/me/onboarding',
          expect.anything(),
        ),
      )
      expect(screen.queryByText('Finish setting up')).toBeNull()
      view.unmount()
    }
  })

  it('leaves a far behind release to the status strip', async () => {
    stubApi({ notice: true, latest: '0.8.9' })
    show()
    await screen.findByText('Automatic updates on')
    expect(screen.queryByText('Update available')).toBeNull()
  })

  it('says so when dismissing the auto update notice fails', async () => {
    const add = vi.spyOn(toast, 'add')
    stubApi({ notice: true })
    const read = vi.mocked(fetch).getMockImplementation()
    vi.mocked(fetch).mockImplementation((url, init) =>
      init?.method === 'POST'
        ? Promise.resolve(new Response('{}', { status: 500 }))
        : (read?.(url, init) ?? Promise.reject(new Error('unstubbed'))),
    )
    show()
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Dismiss the automatic updates notice',
      }),
    )
    await waitFor(() =>
      expect(add).toHaveBeenCalledWith(
        expect.objectContaining({ type: 'error' }),
      ),
    )
    add.mockRestore()
  })
})
