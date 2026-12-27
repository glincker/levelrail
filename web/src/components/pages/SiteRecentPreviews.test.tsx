import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { SiteRecentPreviews } from './SiteRecentPreviews'

const refetch = vi.fn()
let error: Error
vi.mock('../../queries/pagePreviews', () => ({
  usePagePreviews: () => ({ isError: true, error, refetch }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@/components/LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('SiteRecentPreviews load failure', () => {
  afterEach(cleanup)

  it('shows a retry, not the empty state', async () => {
    error = new ApiError(500, 'boom')
    render(<SiteRecentPreviews name="docs" onConnectGit={() => {}} />)
    expect(screen.queryByText('overview.previews.none')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(
      <SiteRecentPreviews name="docs" onConnectGit={() => {}} />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
