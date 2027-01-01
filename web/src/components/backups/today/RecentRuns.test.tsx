import '../../../i18n'
import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQuery } from '@/test/renderWithQuery'
import type { CoverageRow } from '../../../types/backupCoverage'
import { RecentRuns } from './RecentRuns'

const row: CoverageRow = {
  kind: 'database',
  name: 'orders',
  state: 'failing',
  primary_action: 'restore',
  total_bytes: 0,
  backup_count: 1,
  encrypted: false,
}

function stub(body: unknown, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status })),
    ),
  )
}

function view() {
  renderWithQuery(
    <AllI18n>
      <RecentRuns row={row} />
    </AllI18n>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecentRuns', () => {
  it('shows why a run failed', async () => {
    stub([
      {
        id: '1',
        resource_kind: 'database',
        target_id: 't1',
        status: 'failed',
        error: 'disk full',
        started_at: '2026-10-10T03:00:00Z',
      },
    ])
    view()
    expect(await screen.findByText('disk full')).toBeInTheDocument()
  })

  it('says so when history cannot be read', async () => {
    stub({ error: 'no access' }, 403)
    view()
    expect(await screen.findByRole('alert')).toHaveTextContent('no access')
  })
})
