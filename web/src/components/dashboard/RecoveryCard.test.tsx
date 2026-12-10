import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import RecoveryCard from './RecoveryCard'
import '../../i18n'
import type { ControlPlaneDr } from '../../queries/controlPlaneDr'
import type { BackupReadiness } from '../../types/backupReadiness'

interface Query {
  data?: unknown
  isError: boolean
  isPending: boolean
}

const ok = (data: unknown): Query => ({
  data,
  isError: false,
  isPending: false,
})

const state = vi.hoisted(() => {
  const initial: {
    root: boolean
    readiness: unknown
    dr: unknown
    rehydrate: unknown
    rehydrateEnabled?: boolean
    targets?: unknown[]
  } = {
    root: false,
    readiness: undefined,
    dr: undefined,
    rehydrate: undefined,
  }
  return initial
})

vi.mock('@tanstack/react-query', async (original) => ({
  ...(await original<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ data: [], isError: false, isPending: false }),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => state.root }))
vi.mock('../../queries/backupReadiness', () => ({
  useBackupReadiness: () => state.readiness,
}))
vi.mock('../../queries/controlPlaneDr', () => ({
  useControlPlaneDr: () => state.dr,
}))
vi.mock('../../queries/resilience', () => ({
  useResilienceReport: () => ({
    data: { scenarios: [], latest: [], not_yet_measured: [] },
    isError: false,
    isPending: false,
  }),
}))
vi.mock('../../queries/rehydrate', () => ({
  useRehydrateReport: (enabled: boolean) => {
    state.rehydrateEnabled = enabled
    return state.rehydrate
  },
}))
vi.mock('../../queries/backupTargets', () => ({
  useBackupTargetsOptional: () => ({ data: state.targets }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [{ name: 'orders', engine: 'postgres' }] }),
}))
vi.mock('../backups/ProtectPlanDialog', () => ({
  ProtectPlanDialog: () => null,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

const readiness = (
  reasons: BackupReadiness['resources'][number]['reasons'],
): BackupReadiness => {
  const verdict = reasons[0]?.verdict ?? 'ready'
  return {
    verdict,
    thresholds: {
      max_backup_age_hours: 1,
      max_verify_age_hours: 1,
      max_copy_lag_hours: 1,
      max_running_hours: 1,
    },
    summary: {
      total: 1,
      ready: verdict === 'ready' ? 1 : 0,
      at_risk: 0,
      not_ready: 0,
      unknown: 0,
      without_loss_window: 0,
    },
    resources: [{ kind: 'database', name: 'orders', verdict, reasons }],
  }
}

const dr = (configured: boolean) =>
  ({
    configured,
    enabled: configured,
    warnings: [],
    last_backup_at: configured ? '2026-01-01T00:00:00Z' : undefined,
    checklist: {
      destination_chosen: configured,
      recipient_set: configured,
      escrow_acknowledged: configured,
      drill_passed: configured,
    },
  }) as unknown as ControlPlaneDr

describe('RecoveryCard', () => {
  beforeEach(() => {
    state.root = false
    state.readiness = ok(readiness([]))
    state.dr = ok(dr(true))
    state.rehydrate = ok(null)
    state.targets = [{ id: 'bt' }]
  })

  it('says ready only when every source is proven', async () => {
    render(<RecoveryCard />)
    expect(await screen.findByText('Ready')).toBeInTheDocument()
    expect(state.rehydrateEnabled).toBe(false)
  })

  it('never reads ready when a source failed, even with cached data', async () => {
    state.dr = { data: dr(true), isError: true, isPending: false }
    render(<RecoveryCard />)
    expect(await screen.findByText('Cannot confirm')).toBeInTheDocument()
    expect(screen.queryByText('Ready')).not.toBeInTheDocument()
    expect(
      screen.getByText('Not checked: Control plane backup.'),
    ).toBeInTheDocument()
  })

  it('lists a gap with the control that fixes it', async () => {
    state.readiness = ok(
      readiness([{ code: 'no_off_box', verdict: 'at_risk', text: '' }]),
    )
    render(<RecoveryCard />)
    expect(await screen.findByText('Gaps')).toBeInTheDocument()
    expect(screen.getByText('Add off-server copy')).toHaveAttribute(
      'href',
      '/settings/backup-targets',
    )
  })

  it('says not set up when nothing is backed up anywhere', async () => {
    state.readiness = ok(
      readiness([
        { code: 'no_backup', verdict: 'not_ready', text: '' },
        { code: 'no_schedule', verdict: 'not_ready', text: '' },
      ]),
    )
    state.dr = ok(dr(false))
    render(<RecoveryCard />)
    expect(await screen.findByText('Not set up')).toBeInTheDocument()
    expect(screen.getByText('Fix backups')).toBeInTheDocument()
  })

  it('sends a fix to backup targets when none exists', async () => {
    state.targets = []
    state.readiness = ok(
      readiness([{ code: 'no_schedule', verdict: 'not_ready', text: '' }]),
    )
    render(<RecoveryCard />)
    expect(await screen.findByText('Add backup target')).toHaveAttribute(
      'href',
      '/settings/backup-targets',
    )
  })

  it('shares one control between gaps fixed the same way', async () => {
    const one = readiness([
      { code: 'no_schedule', verdict: 'not_ready', text: '' },
    ])
    const [first] = one.resources
    state.readiness = ok({
      ...one,
      resources: ['a', 'b', 'c', 'd'].map((name) => ({ ...first, name })),
    })
    render(<RecoveryCard />)
    expect(await screen.findByText('a, b, c +1 more')).toBeInTheDocument()
    expect(screen.getAllByText('Fix backups')).toHaveLength(1)
  })

  it('shows the server recovery report to root only', async () => {
    state.root = true
    state.rehydrate = ok({
      state: 'partial',
      summary: { failed: 1, blocked: 0 },
    })
    render(<RecoveryCard />)
    expect(await screen.findByText(/1 failed, 0 blocked/)).toBeInTheDocument()
    expect(state.rehydrateEnabled).toBe(true)
  })
})
