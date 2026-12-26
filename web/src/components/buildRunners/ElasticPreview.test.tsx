import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ElasticPreviewCard } from './RunnersPanel'

vi.mock('../../queries/buildRunners', () => ({
  useBuildRunners: vi.fn(),
  useElasticPreview: (enabled: boolean) => ({
    data: enabled
      ? { enabled: false, provisions: null, destroys: [], refusals: null }
      : undefined,
    isError: false,
    isFetching: false,
    refetch: vi.fn(),
  }),
}))

describe('ElasticPreviewCard', () => {
  it('shows a plan only and says when elastic is off', async () => {
    render(<ElasticPreviewCard />)
    expect(screen.queryByText('runners.elastic.planOnly')).toBeNull()
    await userEvent.click(
      screen.getByRole('button', { name: 'runners.elastic.preview' }),
    )
    expect(screen.getByText('runners.elastic.planOnly')).toBeInTheDocument()
    expect(screen.getByText('runners.elastic.off')).toBeInTheDocument()
    expect(screen.getByText('runners.elastic.nothing')).toBeInTheDocument()
  })
})
