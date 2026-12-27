import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { PipelineStepCacheCard } from './PipelineStepCacheCard'

const refetch = vi.fn()
let error: Error
vi.mock('../queries/pipelineRunActions', () => ({
  usePipelineStepCache: () => ({ error, refetch }),
  useClearPipelineStepCache: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('PipelineStepCacheCard load failure', () => {
  afterEach(cleanup)

  it('shows a retry instead of vanishing', async () => {
    error = new ApiError(500, 'boom')
    render(<PipelineStepCacheCard appName="web" />)
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 404, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(<PipelineStepCacheCard appName="web" />)
    expect(container).toBeEmptyDOMElement()
  })
})
