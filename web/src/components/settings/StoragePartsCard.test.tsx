import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { StoragePartsCard } from './StoragePartsCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('StoragePartsCard compact', () => {
  it('asks first, then shows the reason the server skipped', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            init?.method === 'POST'
              ? {
                  compacted: false,
                  reason: 'not enough free space to reclaim',
                  bytes_before: 1,
                  bytes_after: 1,
                }
              : url.includes('db-space')
                ? { total_bytes: 1, reclaimable_bytes: 0, parts: [] }
                : { targets: [] },
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<StoragePartsCard />)
    await userEvent.click(
      screen.getByRole('button', { name: 'Compact database' }),
    )
    expect(fetchMock).not.toHaveBeenCalledWith(
      '/api/v1/system/db-space/compact',
      { method: 'POST' },
    )
    await userEvent.click(screen.getByRole('button', { name: 'Compact' }))
    expect(
      await screen.findByText(/not enough free space to reclaim/),
    ).toBeInTheDocument()
  })
})
