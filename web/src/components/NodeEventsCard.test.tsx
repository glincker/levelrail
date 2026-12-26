import '@/test/allI18n'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NodeEventsCard } from './NodeEventsCard'

const useNodeEvents = vi.fn()
vi.mock('../queries/nodes', () => ({
  useNodeEvents: (id: string) => useNodeEvents(id) as unknown,
}))

vi.mock('./LoadError', () => ({
  LoadError: ({ title, onRetry }: { title: string; onRetry: () => void }) => (
    <div role="alert">
      {title}
      <button type="button" onClick={onRetry}>
        Retry
      </button>
    </div>
  ),
}))

describe('NodeEventsCard', () => {
  afterEach(() => {
    cleanup()
    useNodeEvents.mockReset()
  })

  it('shows an accessible loading state', () => {
    useNodeEvents.mockReturnValue({ isPending: true, isError: false })
    render(<NodeEventsCard nodeId="n1" />)
    expect(
      screen.getByRole('status', { name: 'Loading connection history' }),
    ).toBeInTheDocument()
  })

  it('announces an error and retries', () => {
    const refetch = vi.fn()
    useNodeEvents.mockReturnValue({
      isPending: false,
      isError: true,
      refetch,
    })
    render(<NodeEventsCard nodeId="n1" />)
    expect(screen.getByRole('alert')).toHaveTextContent('unavailable')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it('shows the empty state', () => {
    useNodeEvents.mockReturnValue({
      isPending: false,
      isError: false,
      data: [],
    })
    render(<NodeEventsCard nodeId="n1" />)
    expect(screen.getByText('No status changes recorded yet.')).toBeVisible()
  })

  it('lists transitions', () => {
    useNodeEvents.mockReturnValue({
      isPending: false,
      isError: false,
      data: [
        {
          created_at: '2026-09-22T10:00:00Z',
          from_status: 'online',
          to_status: 'offline',
        },
        {
          created_at: '2026-09-22T10:00:00Z',
          from_status: 'offline',
          to_status: 'online',
        },
      ],
    })
    render(<NodeEventsCard nodeId="n1" />)
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    expect(useNodeEvents).toHaveBeenCalledWith('n1')
  })
})
