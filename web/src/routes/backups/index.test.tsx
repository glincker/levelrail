import type { ReactNode } from 'react'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { shouldPromptForBackupTarget, Route } from './index'
import type { Brand } from '../../types/brand'
import type {
  BackupCoverage,
  BackupPosture,
  StorageOrphans,
} from '../../types/backupCoverage'
import type { BackupReadiness } from '../../types/backupReadiness'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: '',
    PrimaryColor: '#000000',
    LogoSVG: '',
    DocsURL: '',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

const location = vi.hoisted(() => {
  let search: { tab?: string } = {}
  const listeners = new Set<() => void>()
  return {
    get: () => search,
    set: (next: { tab?: string }) => {
      search = next
      listeners.forEach((l) => l())
    },
    subscribe: (l: () => void) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
  }
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ to, children }: { to?: string; children?: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
    useSearch: () => useSyncExternalStore(location.subscribe, location.get),
    useNavigate:
      () =>
      (opts: { search?: { tab?: string } }): Promise<void> => {
        location.set(opts.search ?? {})
        return Promise.resolve()
      },
  }
})

const PUBLIC_KEY = 'age1publickeyshouldneverprintinline'

function coverage(overrides: Partial<BackupCoverage> = {}): BackupCoverage {
  return {
    summary: {
      total: 2,
      protected: 1,
      verified: 1,
      unverified: 0,
      never_ran: 0,
      failing: 0,
      unprotected: 1,
      scratch: 0,
      storage_bytes: 2048,
      last_verified_restore: '2026-10-09T03:00:00Z',
      next_run: '2026-10-12T03:00:00Z',
    },
    resources: [
      {
        kind: 'database',
        name: 'orders',
        state: 'unprotected',
        reason: 'no backup schedule',
        primary_action: 'protect',
        total_bytes: 0,
        backup_count: 0,
        encrypted: false,
      },
      {
        kind: 'volume',
        app_name: 'web',
        name: 'uploads',
        state: 'verified',
        primary_action: 'restore',
        schedule: '0 3 * * *',
        target_id: 't1',
        last_backup_at: '2026-10-10T03:00:00Z',
        last_verified_at: '2026-10-09T03:00:00Z',
        total_bytes: 2048,
        backup_count: 3,
        encrypted: true,
      },
    ],
    targets: [{ id: 't1', name: 'offsite', provider: 'r2' }],
    defaults: { schedule: '0 3 * * *', retain: 7, retain_days: 30 },
    encryption: {
      enabled: true,
      recipient: PUBLIC_KEY,
      codec: 'zstd+age',
      key_stored_off_box: false,
    },
    ...overrides,
  }
}

const NO_ORPHANS: StorageOrphans = {
  orphans: [],
  total_bytes: 0,
  threshold_bytes: 1 << 30,
}

const READINESS: BackupReadiness = {
  verdict: 'unknown',
  thresholds: {
    max_backup_age_hours: 30,
    max_verify_age_hours: 336,
    max_copy_lag_hours: 6,
    max_running_hours: 6,
  },
  summary: {
    total: 1,
    ready: 0,
    at_risk: 0,
    not_ready: 0,
    unknown: 1,
    without_loss_window: 1,
  },
  resources: [
    {
      kind: 'database',
      name: 'ledger',
      verdict: 'unknown',
      reasons: [{ code: 'never_verified', text: 'never verified' }],
    },
  ],
}

const POSTURE: BackupPosture = {
  generated_at: '2026-10-10T03:00:00Z',
  summary: { total: 0, ok: 0, over_target: 0, no_data: 0, unprotected: 0 },
  restore_bytes_per_second: 0,
  target_rpo_hours: 24,
  target_rto_minutes: 60,
}

function stubFetch(
  cov: BackupCoverage,
  orphans: StorageOrphans = NO_ORPHANS,
  attempts: object[] = [],
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url =
        typeof input === 'string'
          ? input
          : input instanceof URL
            ? input.href
            : input.url
      const body = url.includes('/backups/posture')
        ? POSTURE
        : url.includes('/connections/compatible')
          ? { mode: 'none', candidates: [] }
          : url.includes('/backups/readiness')
            ? READINESS
            : url.includes('/backups/coverage')
              ? cov
              : url.includes('/storage/orphans')
                ? orphans
                : url.includes('/backups/health')
                  ? {
                      resources: [],
                      targets: [],
                      encryption: { enabled: false },
                    }
                  : url.endsWith('/api/v1/backups')
                    ? attempts
                    : url.includes('/backup-targets')
                      ? []
                      : []
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
}

function renderPage() {
  const queryClient = createTestQueryClient()
  const Page = Route.options.component!
  return render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <Page />
      </QueryClientProvider>
    </AllI18n>,
  )
}

async function openTab(name: string) {
  const user = userEvent.setup()
  const group = await screen.findByRole('radiogroup', {
    name: 'Backups sections',
  })
  await user.click(within(group).getByRole('radio', { name }))
}

beforeEach(() => {
  act(() => {
    location.set({})
  })
})

describe('recovery readiness anchor', () => {
  it('exists on the empty state, where the command palette links', async () => {
    stubFetch(coverage({ targets: [], resources: [] }))
    renderPage()
    await waitFor(() => {
      expect(document.getElementById('readiness-title')).not.toBeNull()
    })
  })
})

describe('shouldPromptForBackupTarget', () => {
  it('is false while loading, true only with zero loaded targets', () => {
    expect(shouldPromptForBackupTarget(true, 0)).toBe(false)
    expect(shouldPromptForBackupTarget(false, 0)).toBe(true)
    expect(shouldPromptForBackupTarget(false, 1)).toBe(false)
  })
})

describe('backups page', () => {
  beforeEach(() => {
    vi.unstubAllGlobals()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('never shows an unproven resource as ready', async () => {
    stubFetch(coverage())
    renderPage()
    await openTab('Settings')

    const section = await screen.findByRole('region', {
      name: 'Could you recover today?',
    })
    expect(within(section).getByText('ledger')).toBeInTheDocument()
    expect(
      within(section).getByText('No restore has been proven to work'),
    ).toBeInTheDocument()
    expect(within(section).queryByText('Ready')).not.toBeInTheDocument()
  })

  it('walks a first run: no destination shows the setup steps, not an empty table', async () => {
    stubFetch(coverage({ targets: [], resources: [] }))
    renderPage()

    expect(
      await screen.findByRole('heading', { name: 'Set up backups' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('radiogroup', { name: 'Provider' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Protect everything' }),
    ).not.toBeInTheDocument()
  })

  it('warns loudly when local disk is chosen as the destination', async () => {
    const user = userEvent.setup()
    stubFetch(coverage({ targets: [], resources: [] }))
    renderPage()

    await user.click(await screen.findByRole('radio', { name: /Local disk/ }))

    const warning = await screen.findByText(/lost with the machine/)
    expect(warning.closest('[role="alert"]')).not.toBeNull()
  })

  it('leads with the verdict, the next jobs and every resource with its state', async () => {
    stubFetch(coverage())
    renderPage()

    expect(
      await screen.findByRole('heading', {
        name: '1 of 2 have a proven restore.',
      }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Protect everything' }),
    ).toBeInTheDocument()
    expect(screen.getByText('Not protected')).toBeInTheDocument()
    expect(screen.getByText('Proven')).toBeInTheDocument()
    expect(screen.getByText('orders has no schedule.')).toBeInTheDocument()
    expect(
      screen.getAllByRole('button', { name: 'Protect' }).length,
    ).toBeGreaterThan(0)
    expect(screen.getByRole('button', { name: 'Restore' })).toBeInTheDocument()
  })

  it('lists resources as rows, not a wide table', async () => {
    stubFetch(coverage())
    renderPage()
    await screen.findByRole('button', { name: 'Restore' })

    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    const list = document.getElementById('coverage-list')!
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(2)
    for (const row of rows) {
      expect(row.className).not.toMatch(/\bmin-w-\[/)
    }
  })

  it('never prints the public key inline and offers a copy button in a disclosure', async () => {
    stubFetch(coverage())
    renderPage()
    await openTab('Settings')
    await screen.findByRole('button', {
      name: 'I stored it off this server',
    })

    expect(document.body).not.toHaveTextContent(PUBLIC_KEY)
    expect(
      screen.getByText(/not confirmed that the private key is stored/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'I stored it off this server' }),
    ).toBeInTheDocument()
  })

  it('hides the key warning once the key is acknowledged', async () => {
    const cov = coverage()
    cov.encryption.key_stored_off_box = true
    stubFetch(cov)
    renderPage()
    await openTab('Settings')
    await screen.findByRole('heading', { name: 'Orphaned data' })

    expect(
      screen.queryByText(/not confirmed that the private key is stored/),
    ).not.toBeInTheDocument()
  })

  it('shows the attempts table without asking', async () => {
    stubFetch(coverage(), NO_ORPHANS, [
      {
        id: 'run-1',
        resource_kind: 'database',
        database_name: 'ledger',
        target_id: 't1',
        status: 'succeeded',
        size_bytes: 1024,
        started_at: '2026-10-10T03:00:00Z',
      },
    ])
    renderPage()
    await openTab('History')

    expect(
      await screen.findByRole('table', { name: 'Backup activity' }),
    ).toBeInTheDocument()
  })

  it('requires the volume name typed before orphaned data is reclaimed', async () => {
    const user = userEvent.setup()
    stubFetch(coverage(), {
      orphans: [
        {
          id: 'db-gone-data',
          name: 'db-gone-data',
          size_bytes: 5 * 1024 * 1024,
          age_days: 12,
          belonged_to: { kind: 'database', name: 'gone', role: 'data' },
          backup_count: 0,
        },
      ],
      total_bytes: 5 * 1024 * 1024,
      threshold_bytes: 1 << 30,
    })
    renderPage()
    await openTab('Settings')

    const panel = (
      await screen.findByRole('heading', { name: 'Orphaned data' })
    ).closest('section')!
    expect(await within(panel).findByText('No backup')).toBeInTheDocument()
    await user.click(within(panel).getByRole('button', { name: 'Reclaim' }))

    const confirm = await screen.findByRole('button', {
      name: 'Delete this data',
    })
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'db-gone-data')
    await waitFor(() => {
      expect(confirm).toBeEnabled()
    })
  })
})
