import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'

const save = vi.fn<(update: unknown) => Promise<void>>(() => Promise.resolve())

vi.mock('../../queries/meOnboarding', () => ({
  useMeOnboarding: () => ({ data: { state: 'in_progress' } }),
  useSetOnboarding: () => ({ mutateAsync: save }),
}))
vi.mock('./OnboardingFlow', () => ({
  OnboardingFlow: () => (
    <div data-last-step="">
      <a href="/apps/new">deploy</a>
    </div>
  ),
}))

import { OnboardingModal } from './OnboardingModal'

describe('OnboardingModal', () => {
  it('completes setup when a link leaves the last step', async () => {
    const close = vi.fn()
    render(<OnboardingModal onClose={close} />, { wrapper: Wrap })
    fireEvent.click(screen.getByText('deploy'))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith({ state: 'completed' }),
    )
    expect(save).not.toHaveBeenCalledWith({ state: 'snoozed' })
    expect(close).toHaveBeenCalled()
  })
})
