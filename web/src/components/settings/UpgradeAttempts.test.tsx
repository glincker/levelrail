import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { UpgradeAttempts } from './UpgradeAttempts'

const refetch = vi.fn()
let error: Error
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ isError: true, error, refetch }),
}))
vi.mock('../../queries/selfUpgrade', () => ({
  selfUpgradeAttemptsQueryOptions: () => ({}),
}))
vi.mock('./updates/AttemptRow', () => ({ AttemptRow: () => null }))
vi.mock('./updates/AttemptsSummary', () => ({ AttemptsSummary: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('UpgradeAttempts load failure', () => {
  afterEach(cleanup)

  it('shows a retry, not the empty history', async () => {
    error = new ApiError(500, 'boom')
    render(<UpgradeAttempts />)
    expect(screen.queryByText('selfUpgrade.noAttempts')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(<UpgradeAttempts />)
    expect(container).toBeEmptyDOMElement()
  })
})
