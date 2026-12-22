import type { AnchorHTMLAttributes, ReactNode } from 'react'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { DashboardHome } from './DashboardHome'
import { NextStepsView } from './NextSteps'
import type { Problem } from '../../lib/dashboardProblems'
import type { AppListEntry } from '../../types/appDetail'
import commonEn from '../../locales/en/common.json'
import dashboardEn from '../../locales/en/dashboard.json'
import firstRunEn from '../../locales/en/firstRun.json'
import getStartedEn from '../../locales/en/getStarted.json'
import onboardingEn from '../../locales/en/onboarding.json'
import { createTestQueryClient } from '@/test/testQueryClient'

// A dedicated instance with the real dashboard.json resources loaded
// synchronously, same reasoning as AutoRollbackCard.test.tsx's own.
const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['dashboard', 'common', 'firstRun', 'onboarding', 'getStarted'],
  defaultNS: 'dashboard',
  fallbackNS: 'common',
  resources: {
    en: {
      dashboard: dashboardEn,
      common: commonEn,
      firstRun: firstRunEn,
      onboarding: onboardingEn,
      getStarted: getStartedEn,
    },
  },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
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
vi.mock('../CreateResourceWizard', () => ({
  CreateResourceWizard: ({ trigger }: { trigger: ReactNode }) => <>{trigger}</>,
}))
vi.mock('../getStarted/FirstDeploy', () => ({
  FirstDeploy: ({ secondary }: { secondary?: boolean }) => (
    <button type="button">
      {secondary ? 'Deploy folded' : 'Deploy sample app'}
    </button>
  ),
}))
vi.mock('../FleetResourceChart', () => ({ FleetResourceChart: () => null }))
vi.mock('../FleetUtilizationSummary', () => ({
  FleetUtilizationSummary: () => null,
}))
vi.mock('../TopResourceConsumers', () => ({ TopResourceConsumers: () => null }))
vi.mock('../../hooks/useBrand', () => ({ useBrand: () => ({ Name: 'Acme' }) }))
const root = vi.hoisted(() => ({ value: false }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))

function makeApp(name: string, healthy: boolean): AppListEntry {
  return {
    name,
    image: 'nginx',
    port: 80,
    status: healthy
      ? { label: 'Healthy', variant: 'success' }
      : { label: 'Attention needed', variant: 'destructive' },
  } as AppListEntry
}

function routeFetch(handlers: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const key =
        `=${String(url)}` in handlers
          ? `=${String(url)}`
          : Object.keys(handlers).find(
              (k) => !k.startsWith('=') && String(url).includes(k),
            )
      const ok = key !== undefined
      return Promise.resolve({
        ok,
        status: ok ? 200 : 404,
        headers: new Headers(),
        json: () => Promise.resolve(ok ? handlers[key] : { error: 'nf' }),
      } as unknown as Response)
    }),
  )
}

function renderPendingHome() {
  window.localStorage.clear()
  window.localStorage.setItem('dashboard.tab.v1', 'start')
  const qc = createTestQueryClient()
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={qc}>
        <DashboardHome />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

function renderHome(apps: AppListEntry[], tab: string | null = 'start') {
  window.localStorage.clear()
  if (tab) window.localStorage.setItem('dashboard.tab.v1', tab)
  const qc = createTestQueryClient()
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={qc}>
        <DashboardHome
          summary={{
            total: apps.length,
            running: apps.filter((a) => a.status.variant === 'success').length,
            failing: apps.filter((a) => a.status.variant === 'destructive')
              .length,
            deploying: 0,
            stopped: 0,
            attention: 0,
            by_environment: {},
          }}
          sample={apps}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const SERIES = {
  app: 'web',
  summary: {
    has_traffic: true,
    rate_per_sec: 3,
    error_rate_5xx: 0,
    p95_ms: 50,
  },
  points: [],
}

// Warm the lazy chunks so their first-use compile is not charged to a findBy.
beforeAll(async () => {
  await Promise.all([
    import('./UsageDetailsBody'),
    import('../RecentAlertsCard'),
  ])
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DashboardHome', () => {
  it('paints the Start tab in sections while summary and sample are pending', async () => {
    routeFetch({ '/api/v1/apps?limit=1': [{ name: 'web' }] })
    renderPendingHome()
    expect(
      await screen.findByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
    expect(
      document.querySelectorAll('[aria-busy="true"]').length,
    ).toBeGreaterThan(1)
    expect(screen.queryByText('Deploy sample app')).not.toBeInTheDocument()
  })

  it('keeps the tab bar live and skeletons only the panel while the boards list is pending', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    )
    window.localStorage.clear()
    window.localStorage.setItem('dashboard.tab.v1', 'd:abc')
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <DashboardHome
            summary={{
              total: 3,
              running: 3,
              failing: 0,
              deploying: 0,
              stopped: 0,
              attention: 0,
              by_environment: {},
            }}
            sample={[makeApp('web', true)]}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('tab', { name: 'Start' }),
    ).toBeInTheDocument()
    const panel = screen.getByRole('tabpanel')
    expect(panel.querySelectorAll('[aria-busy="true"]')).toHaveLength(1)
  })

  it('shows the deploys section from the sample while the fleet summary is still pending', async () => {
    routeFetch({ '/api/v1/apps?limit=1': [{ name: 'web' }] })
    window.localStorage.clear()
    window.localStorage.setItem('dashboard.tab.v1', 'start')
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <DashboardHome sample={[makeApp('web', true)]} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('region', { name: 'Recent deploys' }),
    ).toBeInTheDocument()
    // The summary-backed tiles stay a skeleton and do not block the section above.
    expect(
      document.querySelectorAll('[aria-busy="true"]').length,
    ).toBeGreaterThan(0)
  })

  it('lands on Metrics when apps exist and no tab was chosen', async () => {
    routeFetch({})
    renderHome([makeApp('web', true), makeApp('api', true)], null)
    expect(
      await screen.findByRole('tab', { name: 'Metrics', selected: true }),
    ).toBeInTheDocument()
    expect(screen.queryByText('Deploy sample app')).not.toBeInTheDocument()
  })

  it('lands on Start while onboarding even if Metrics was stored', async () => {
    routeFetch({})
    renderHome([makeApp('web', true)], 'metrics')
    expect(
      await screen.findByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
  })

  it('keeps the last chosen tab over the apps default', async () => {
    routeFetch({})
    renderHome([makeApp('web', true)], 'start')
    expect(
      await screen.findByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
  })

  it('lands on Start with no apps and explains the empty Metrics tab', async () => {
    routeFetch({})
    renderHome([], null)
    expect(
      await screen.findByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: 'Metrics' }))
    expect(await screen.findByText('No metrics yet')).toBeInTheDocument()
    fireEvent.click(
      screen.getByRole('button', { name: 'Deploy your first app' }),
    )
    expect(
      screen.getByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
  })

  it('treats apps hidden by the scope filter as an existing install', async () => {
    routeFetch({ '/api/v1/apps?limit=1': [{ name: 'web' }] })
    renderHome([], null)
    expect(
      await screen.findByRole('tab', { name: 'Metrics', selected: true }),
    ).toBeInTheDocument()
  })

  it('first run shows the first-deploy path and no feature pitch', async () => {
    routeFetch({})
    renderHome([])
    expect(
      await screen.findByRole(
        'button',
        { name: 'Deploy sample app' },
        { timeout: 5000 },
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Metrics' })).toBeInTheDocument()
    expect(screen.queryByText('Quick start')).not.toBeInTheDocument()
    expect(screen.queryByText('Add a node')).not.toBeInTheDocument()
    expect(screen.queryByText('What Acme does')).not.toBeInTheDocument()
    expect(
      screen.queryByText(/Rolling, recreate, or blue-green strategy/),
    ).not.toBeInTheDocument()
  })

  it('first run leads with setup when the onboarding card applies', async () => {
    routeFetch({
      '/api/v1/me/onboarding': {
        enabled: true,
        state: 'not_started',
        current_step: 'welcome',
      },
    })
    renderHome([])
    expect(
      (await screen.findAllByText('Set up your dashboard')).length,
    ).toBeGreaterThan(0)
    expect(
      screen.getByRole('button', { name: 'Deploy folded' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('tab', { name: 'Start', selected: true }),
    ).toBeInTheDocument()
  })

  it('shows one quickstart card for an admin and no second checklist', async () => {
    root.value = true
    try {
      const apps = [makeApp('web', true)]
      routeFetch({
        '=/api/v1/apps?status=failing&limit=100': apps,
        '/api/v1/me/quickstart': {
          steps: [
            {
              id: 'first_deploy',
              done: false,
              skipped: false,
              href: '/apps',
              optional: false,
            },
          ],
          done: 0,
          total: 1,
          next_step: 'first_deploy',
          dismissed: false,
        },
      })
      renderHome(apps)
      expect(
        await screen.findAllByRole('region', { name: 'First deploy' }),
      ).toHaveLength(1)
    } finally {
      root.value = false
    }
  })

  it('populated with no attention shows a healthy pill, tiles and app quick start', async () => {
    const apps = [makeApp('web', true)]
    routeFetch({
      '=/api/v1/apps?status=failing&limit=100': apps,
      '/requests': SERIES,
      deploy: [],
      nodes: [],
      gpus: [],
      certificates: [],
      'system/doctor': { ok: true, checks: [] },
      'system/status': { docker_connected: true },
    })
    renderHome(apps)
    expect(await screen.findByText(/apps? healthy/)).toBeInTheDocument()
    expect(screen.getAllByText('1 / 1')).toHaveLength(2)
    expect(
      screen.getByRole('region', { name: 'Recommended next steps' }),
    ).toBeInTheDocument()
    expect(
      await screen.findByText(/Nothing needs your attention\. 1 of 1 apps/),
    ).toBeInTheDocument()
  })

  it('puts setup and hardening advice on one quiet line, not in incidents', async () => {
    const apps = [makeApp('web', true)]
    routeFetch({
      '=/api/v1/apps?status=failing&limit=100': apps,
      '/attention/feed': {
        items: [
          {
            id: 'docker_guard:ready',
            severity: 'info',
            kind: 'docker_guard',
            subject: 'ready',
            title: 'Docker API guard needs a decision',
            detail: 'audit mode saw no would-be denials',
            action: 'Switch to enforce',
            link: '/settings/security',
            class: 'recommendation',
          },
          {
            id: 'docker_guard:would-deny',
            severity: 'warning',
            kind: 'docker_guard',
            subject: 'would-deny',
            title: 'Docker API guard needs a decision',
            detail: 'audit mode would deny 2 requests',
            action: 'Review',
            link: '/settings/security',
            class: 'recommendation',
          },
        ],
      },
      '/requests': SERIES,
      deploy: [],
      nodes: [],
      gpus: [],
      certificates: [
        {
          domain: 'internal.example',
          status: 'expired',
          renewal: 'stalled',
          not_before: '2026-01-01T00:00:00Z',
          not_after: '2026-01-01T12:00:00Z',
          source: 'acme',
          tls_owner: 'internal',
        },
      ],
      'system/doctor': {
        ok: true,
        checks: [
          {
            code: 'control_plane_dr',
            name: 'Control plane disaster recovery',
            status: 'warn',
            message: 'off-box encrypted backups are not enabled',
            class: 'recommendation',
          },
        ],
      },
      'system/status': { docker_connected: true },
    })
    renderHome(apps)
    expect(await screen.findByText(/apps? healthy/)).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText('2 recommendations')).toBeInTheDocument()
    })
    expect(screen.queryByText(/Certificate for/)).not.toBeInTheDocument()
  })

  it('ranks apps and databases together in Resources', async () => {
    const apps = [makeApp('web', true)]
    routeFetch({
      '=/api/v1/apps?status=failing&limit=100': apps,
      '=/api/v1/apps/resource-usage': [
        { name: 'web', memory_usage_bytes: 200 * 1024 ** 2, cpu_percent: 2 },
      ],
      '=/api/v1/usage/summary': {
        local_cpu_cores: 4,
        databases: [
          {
            name: 'pg-main',
            memory_usage_bytes: 600 * 1024 ** 2,
            cpu_percent: 1,
          },
        ],
        volumes: {
          scope: 'local',
          total_bytes: 0,
          unknown_count: 0,
          items: [],
        },
        backups: { total_bytes: 0, count: 0, items: [] },
      },
      '=/api/v1/nodes/resource-usage': {
        nodes: [
          {
            node_id: 'local',
            name: 'host-1',
            is_local: true,
            memory_total_bytes: 8 * 1024 ** 3,
            memory_available_bytes: 4 * 1024 ** 3,
            disk_total_bytes: 100 * 1024 ** 3,
            disk_used_bytes: 40 * 1024 ** 3,
            cpu_percent: 3,
          },
        ],
        fleet: {
          node_count: 1,
          nodes_with_memory_capacity: 1,
          nodes_with_disk_capacity: 1,
        },
      },
      '/requests': SERIES,
      deploy: [],
      nodes: [],
      gpus: [],
      certificates: [],
      'system/doctor': { ok: true, checks: [] },
      'system/status': { docker_connected: true },
    })
    renderHome(apps)
    const region = await screen.findByRole('region', { name: 'Resources' })
    await waitFor(() => {
      expect(within(region).getByText('pg-main')).toBeInTheDocument()
    })
    const rows = within(region).getAllByRole('link')
    const names = rows.map((r) => r.textContent ?? '')
    expect(names.findIndex((n) => n.includes('pg-main'))).toBeLessThan(
      names.findIndex((n) => n.includes('web')),
    )
    expect(within(region).getByText('host-1')).toBeInTheDocument()
    expect(within(region).getByText('Memory breakdown')).toBeInTheDocument()
  })

  it('populated with a failing app surfaces it with one-click actions', async () => {
    const apps = [makeApp('web', false)]
    routeFetch({
      '=/api/v1/apps?status=failing&limit=100': apps,
      '/requests': SERIES,
      deploy: [],
      nodes: [],
      gpus: [],
      certificates: [],
      'system/doctor': { ok: true, checks: [] },
      'system/status': { docker_connected: true },
    })
    renderHome(apps)
    expect(await screen.findByText('web is failing')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Restart: web is failing' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Open logs' }),
    ).not.toBeInTheDocument()
    expect(screen.getByText('1 thing needs attention')).toBeInTheDocument()
  })
})

describe('NextStepsView', () => {
  const problem = (n: number): Problem => ({
    id: `app:web${n}`,
    ids: [`app:web${n}`],
    tone: 'danger',
    resource: 'app',
    name: `web${n}`,
    headline: { key: 'appStart', name: `web${n}`, count: 1, port: '' },
    why: 'nameTaken',
    action: { key: 'restart', spec: { kind: 'restart', app: `web${n}` } },
    raw: 'docker: Error response from daemon',
  })
  const quiet = { running: 3, total: 4, deploys: 2 }

  function renderView(problems: Problem[], onRun = vi.fn()) {
    return render(
      <I18nextProvider i18n={testI18n}>
        <NextStepsView
          problems={problems}
          setup={undefined}
          loading={false}
          quiet={quiet}
          onRun={onRun}
        />
      </I18nextProvider>,
    )
  }

  it('shows three plain rows, hides the rest and runs the fix', () => {
    const onRun = vi.fn()
    renderView([1, 2, 3, 4].map(problem), onRun)
    expect(screen.queryByText('web4 cannot start')).not.toBeInTheDocument()
    expect(screen.queryByText(/Error response/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '1 more' }))
    expect(screen.getByText('web4 cannot start')).toBeInTheDocument()
    fireEvent.click(
      screen.getByRole('button', { name: 'Restart: web1 cannot start' }),
    )
    expect(onRun).toHaveBeenCalledWith({ kind: 'restart', app: 'web1' })
  })

  it('celebrates quietly with real numbers when nothing is left', () => {
    renderView([])
    expect(
      screen.getByText(
        'Nothing needs your attention. 3 of 4 apps are running, 2 updates in the last 24 hours.',
      ),
    ).toBeInTheDocument()
  })
})
