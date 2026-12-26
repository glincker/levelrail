import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type { CoverageRow, CoverageSummary } from '../../types/backupCoverage'
import { RestoreProofStrip } from './RestoreProofStrip'

const abilities = vi.hoisted(() => ({ granted: ['write:sensitive'] }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({
    can: (ability: string) => abilities.granted.includes(ability),
  }),
}))

const now = Date.parse('2026-12-20T12:00:00Z')
const recent = new Date(now - 3_600_000).toISOString()

function row(name: string, extra: Partial<CoverageRow> = {}): CoverageRow {
  return {
    kind: 'volume',
    app_name: name,
    name: 'data',
    state: 'unverified',
    primary_action: 'restore',
    total_bytes: 1,
    backup_count: 1,
    encrypted: false,
    last_backup_id: `b-${name}`,
    ...extra,
  }
}

function renderStrip(
  rows: CoverageRow[],
  drills: unknown[] = [],
  targets: unknown[] = [],
  summary: Partial<CoverageSummary> = {},
  posture: Record<string, unknown> = {},
) {
  const onProtect = vi.fn()
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      const body = url.includes('backup-targets')
        ? targets
        : url.includes('posture')
          ? {
              summary: { over_target: 0, ...posture },
              target_rpo_hours: 24,
              target_rto_minutes: 60,
            }
          : drills
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RestoreProofStrip
        rows={rows}
        now={now}
        onProtect={onProtect}
        summary={{
          total: 2,
          protected: 2,
          verified: 1,
          unverified: 1,
          never_ran: 0,
          failing: 0,
          unprotected: 0,
          scratch: 0,
          storage_bytes: 0,
          ...summary,
        }}
      />
    </QueryClientProvider>,
  )
  return onProtect
}

describe('RestoreProofStrip', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    abilities.granted = ['write:sensitive']
  })

  it('hides the test button with only the write ability', async () => {
    abilities.granted = ['write']
    renderStrip([row('bad')])
    expect(await screen.findByText('bad/data')).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Run restore test' }),
    ).toBeNull()
  })

  it('shows the worst app and the test button', async () => {
    renderStrip([
      row('good', { last_drill_at: recent, last_drill_status: 'passed' }),
      row('bad'),
    ])
    expect(await screen.findByText('bad/data')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Run restore test' }),
    ).toBeTruthy()
  })

  it('disables the button while a test runs for that backup', async () => {
    renderStrip(
      [row('bad')],
      [{ id: 'd', backup_id: 'b-bad', status: 'running' }],
    )
    const button = await screen.findByRole('button', {
      name: 'Run restore test',
    })
    await vi.waitFor(() => {
      expect((button as HTMLButtonElement).disabled).toBe(true)
    })
  })

  it('shows a calm line without a button when everything is fresh', () => {
    renderStrip([
      row('good', { last_drill_at: recent, last_drill_status: 'passed' }),
    ])
    expect(screen.getByText('All restore tests are fresh')).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('shows the off-server step, not a failure, for refused backups', async () => {
    renderStrip(
      [
        row('here', {
          target_id: 't1',
          last_drill_at: recent,
          last_drill_status: 'failed',
        }),
      ],
      [],
      [{ id: 't1', provider: 'local', endpoint: 'local://', bucket: 'b' }],
    )
    expect(
      await screen.findByRole('button', { name: 'Add off-server target' }),
    ).toBeTruthy()
    expect(screen.queryByText(/Failed/)).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Run restore test' }),
    ).toBeNull()
  })

  it('offers Protect everything when nothing can be tested', async () => {
    const onProtect = renderStrip([row('x', { backup_count: 0 })], [], [], {
      protected: 1,
      unprotected: 1,
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Protect everything' }),
    )
    expect(onProtect).toHaveBeenCalledTimes(1)
    expect(screen.getByText('1 of 2 resources protected')).toBeTruthy()
  })

  it('shows measured figures and the resources over target', async () => {
    renderStrip(
      [row('bad')],
      [],
      [],
      {},
      { over_target: 2, worst_rpo_seconds: 7200, worst_rto_seconds: 120 },
    )
    expect(
      await screen.findByText('2 resources are over their target'),
    ).toBeTruthy()
    expect(screen.getByText('2h').closest('details')).toBeNull()
    expect(screen.getByText('2m')).toBeTruthy()
  })
})
