import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LoadError } from './LoadError'

vi.mock('./ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

describe('LoadError', () => {
  afterEach(cleanup)

  it('names what failed and retries', async () => {
    const onRetry = vi.fn()
    render(
      <LoadError
        title="load failed"
        error={new Error('x')}
        onRetry={onRetry}
      />,
    )
    expect(screen.getByText('load failed')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'routeError.unreachable.retry' }),
    )
    expect(onRetry).toHaveBeenCalledOnce()
  })
})
