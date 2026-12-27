import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { DiskBudgetCard } from './DiskBudgetCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DiskBudgetCard', () => {
  it('offers apply only after a preview under the budget', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            dry_run: true,
            free_percent: 5,
            budget_percent: 15,
            categories: [
              {
                category: 'images',
                count: 2,
                reclaim_bytes: 10,
                reclaimed_bytes: 0,
              },
            ],
            total_reclaim_bytes: 10,
            total_reclaimed_bytes: 0,
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DiskBudgetCard />)
    expect(
      screen.queryByRole('button', { name: 'Free space' }),
    ).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    expect(
      await screen.findByRole('button', { name: 'Free space' }),
    ).toBeInTheDocument()
    expect(screen.getByText('Unused images (2)')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
