import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type { CoverageRow } from '../../types/backupCoverage'
import { RestoreProofStrip } from './RestoreProofStrip'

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

function renderStrip(rows: CoverageRow[], drills: unknown[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(drills)))),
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

  it('renders nothing when no app has backups', () => {
    renderStrip([row('x', { backup_count: 0 })])
    expect(screen.queryByText('Last restore proof')).toBeNull()
  })
})
