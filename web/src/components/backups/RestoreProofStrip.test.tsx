import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type { CoverageRow } from '../../types/backupCoverage'
import { RestoreProofStrip } from './RestoreProofStrip'

const abilities = vi.hoisted(() => ({ write: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => abilities.write }),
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
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      const body = url.includes('backup-targets') ? targets : drills
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RestoreProofStrip rows={rows} now={now} />
    </QueryClientProvider>,
  )
}

describe('RestoreProofStrip', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    abilities.write = true
  })

  it('hides the test button without the write ability', async () => {
    abilities.write = false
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

  it('renders nothing when no app has backups', () => {
    renderStrip([row('x', { backup_count: 0 })])
    expect(screen.queryByText('Last restore proof')).toBeNull()
  })
})
