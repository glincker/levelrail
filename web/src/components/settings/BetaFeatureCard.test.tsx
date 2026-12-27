import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { RestartNeeded } from './BetaFeatureCard'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@/queries/systemRestart', () => ({
  useSystemRestartInfo: () => ({
    data: { supported: false, hint: 'systemctl restart levelrail' },
    refetch: vi.fn(),
    isFetching: false,
  }),
}))

it('shows the manual restart command without opening anything', () => {
  const { container } = render(<RestartNeeded />)
  // Highlighting splits the command into spans, so match the block's text.
  expect(
    screen.getByRole('group', { name: 'restart.manual' }).textContent,
  ).toContain('systemctl restart levelrail')
  expect(container.querySelector('details')).toBeNull()
})
