import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { AppRecentPreviews } from './AppRecentPreviews'

const refetch = vi.fn()
let error: Error
vi.mock('../../queries/previewEnvironments', () => ({
  usePreviewEnvironments: () => ({ isError: true, error, refetch }),
}))
vi.mock('../../queries/gitSources', () => ({
  useGitSource: () => ({ isLoading: false, data: undefined }),
}))
vi.mock('./useAppUrl', () => ({ useDomainUrl: () => (d: string) => d }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@/components/LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('AppRecentPreviews load failure', () => {
  afterEach(cleanup)

  it('shows a retry, not the empty line', async () => {
    error = new ApiError(500, 'boom')
    render(<AppRecentPreviews name="web" />)
    expect(screen.queryByText('previews.none')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(<AppRecentPreviews name="web" />)
    expect(container).toBeEmptyDOMElement()
  })
})
