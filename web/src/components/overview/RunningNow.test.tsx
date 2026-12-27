import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import type { AppDetail } from '../../types/appDetail'
import RunningNow from './RunningNow'

const refetch = vi.fn()
let error: Error
vi.mock('../../queries/appContainers', () => ({
  useAppContainers: () => ({ isError: true, error, refetch }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@/components/LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

const app = { name: 'web', image: 'web:1' } as AppDetail

describe('RunningNow load failure', () => {
  afterEach(cleanup)

  it('shows a retry instead of vanishing', async () => {
    error = new ApiError(500, 'boom')
    render(<RunningNow app={app} attempts={[]} />)
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(<RunningNow app={app} attempts={[]} />)
    expect(container).toBeEmptyDOMElement()
  })
})
