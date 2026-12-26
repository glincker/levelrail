import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '@/test/renderWithQuery'
import '@/test/allI18n'
import { VolumePolicyDialog } from './VolumePolicyDialog'

describe('VolumePolicyDialog retention preview', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows what would be deleted without opening anything', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('preview')
              ? {
                  delete_count: 2,
                  freed_bytes: 0,
                  items: [{ id: 'b1', at: '2026-01-01', action: 'delete' }],
                }
              : {
                  retain_daily: 1,
                  retain_weekly: 0,
                  retain_monthly: 0,
                  pre_hook: '',
                  post_hook: '',
                  quiesce: '',
                  excludes: [],
                },
          ),
        ),
      ),
    )
    renderWithQuery(
      <VolumePolicyDialog
        app="web"
        volume="data"
        open
        onOpenChange={vi.fn()}
      />,
    )
    expect(await screen.findByText(/2 backups would be deleted/)).toBeVisible()
    expect(screen.getByText('would be deleted')).toBeVisible()
  })
})
