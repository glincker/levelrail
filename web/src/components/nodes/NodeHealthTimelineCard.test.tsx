import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NodeHealthTimelineCard } from './NodeHealthTimelineCard'

const timeline = vi.hoisted(() => ({
  failed: false,
  refetch: vi.fn(),
}))
vi.mock('../LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button type="button" onClick={onRetry}>
      Retry
    </button>
  ),
}))
vi.mock('../../queries/nodeInsight', () => ({
  useNodeTimeline: () =>
    timeline.failed
      ? { isPending: false, isError: true, refetch: timeline.refetch }
      : { isPending: true, isError: false },
  useNodeHardware: () => ({
    data: { status: 'fail', message: 'RAID array is degraded: md2' },
  }),
}))

describe('NodeHealthTimelineCard', () => {
  it('shows a hardware fault reported by the node', () => {
    render(<NodeHealthTimelineCard nodeId="n1" />)
    expect(screen.getByRole('alert').textContent).toContain('md2')
  })

  it('retries a timeline that failed to load', () => {
    timeline.failed = true
    render(<NodeHealthTimelineCard nodeId="n1" />)
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(timeline.refetch).toHaveBeenCalled()
    timeline.failed = false
  })
})
