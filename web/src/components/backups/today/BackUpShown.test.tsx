import '../../../i18n'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQuery } from '@/test/renderWithQuery'
import type { CoverageRow } from '../../../types/backupCoverage'
import { BackUpShown } from './BackUpShown'

const base = {
  state: 'verified',
  primary_action: 'restore',
  total_bytes: 0,
  backup_count: 0,
  encrypted: false,
} as const

const rows: CoverageRow[] = [
  { ...base, kind: 'database', name: 'orders', target_id: 't1' },
  {
    ...base,
    kind: 'volume',
    app_name: 'web',
    name: 'uploads',
    target_id: 't1',
  },
  { ...base, kind: 'database', name: 'fresh', primary_action: 'protect' },
]

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BackUpShown', () => {
  it('starts one backup per protected resource and skips the rest', async () => {
    const posted: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        posted.push(url)
        return Promise.resolve(
          new Response(
            JSON.stringify({ id: 'r', status: 'running', error: 'no' }),
            { status: url.includes('/volumes/') ? 500 : 202 },
          ),
        )
      }),
    )
    renderWithQuery(
      <AllI18n>
        <BackUpShown rows={rows} />
      </AllI18n>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Back up 2 now' }))

    await waitFor(() => {
      expect(posted).toEqual([
        '/api/v1/databases/orders/backups',
        '/api/v1/apps/web/volumes/uploads/backups',
      ])
    })
  })

  it('offers nothing when fewer than two resources can run', () => {
    renderWithQuery(
      <AllI18n>
        <BackUpShown rows={rows.slice(2)} />
      </AllI18n>,
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
