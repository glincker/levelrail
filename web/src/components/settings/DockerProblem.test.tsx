import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DockerProblem } from './DockerProblem'

vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label }: { label: string }) => <a href="/help">{label}</a>,
}))
vi.mock('@/components/BrandIcon', () => ({ BrandIcon: () => <svg /> }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

describe('DockerProblem', () => {
  afterEach(() => {
    cleanup()
    window.sessionStorage.clear()
  })

  it('starts collapsed, expands, and remembers the state', async () => {
    const onRecheck = vi.fn()
    const user = userEvent.setup()
    const props = {
      error:
        'Get "http://%2Fvar%2Fdocker.sock/_ping": context deadline exceeded',
      checking: false,
      onRecheck,
    }
    const { unmount } = render(<DockerProblem {...props} />)
    expect(screen.getByText(/\/var\/docker\.sock/)).toBeVisible()
    expect(screen.getByText('docker ps')).toBeVisible()
    const toggle = screen.getByRole('button', { name: 'dockerProblem.expand' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(toggle)
    expect(
      screen.getByRole('button', { name: 'dockerProblem.collapse' }),
    ).toHaveAttribute('aria-expanded', 'true')
    await user.click(
      screen.getByRole('button', { name: 'dockerDegraded.recheck' }),
    )
    expect(onRecheck).toHaveBeenCalled()
    unmount()
    render(<DockerProblem {...props} />)
    expect(
      screen.getByRole('button', { name: 'dockerProblem.collapse' }),
    ).toBeInTheDocument()
  })
})
