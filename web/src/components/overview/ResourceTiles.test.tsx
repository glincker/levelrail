import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ResourceTiles } from './ResourceTiles'

describe('ResourceTiles on a failed query', () => {
  it('shows the error with a Retry that refetches', async () => {
    const refetch = vi.fn()
    renderWithQueryI18n(
      <ResourceTiles
        reading={{
          isPending: false,
          isError: true,
          error: new Error('metrics unavailable'),
          refetch,
          cpuNow: null,
          memNow: null,
          memLimit: 0,
          cores: 0,
          cpuSeries: [],
          memSeries: [],
        }}
      />,
    )
    expect(await screen.findByText(/metrics unavailable/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledOnce()
  })
})
