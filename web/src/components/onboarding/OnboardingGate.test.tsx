import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

let path = '/welcome'
let state = 'not_started'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => path,
}))
vi.mock('../../queries/meOnboarding', () => ({
  useMeOnboarding: () => ({
    data: { enabled: true, auto_open: state !== 'completed', state },
  }),
}))
vi.mock('./OnboardingModal', () => ({
  OnboardingModal: () => <p>gate modal</p>,
}))

import OnboardingGate from './OnboardingGate'

describe('OnboardingGate', () => {
  it('stays closed after /welcome, even while the flow is unfinished', async () => {
    const view = render(<OnboardingGate />)
    state = 'in_progress'
    path = '/'
    view.rerender(<OnboardingGate />)
    await Promise.resolve()
    expect(screen.queryByText('gate modal')).toBeNull()
  })
})
