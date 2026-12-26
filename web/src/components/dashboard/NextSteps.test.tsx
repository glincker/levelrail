import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NextSteps } from './NextSteps'
import type { SetupGuideStepId } from '../../lib/setupGuide'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => false }))
vi.mock('../../queries/setupGuide', () => ({
  useSetupGuide: () => ({
    data: {
      steps: (['tls', 'connect_node', 'first_app'] as SetupGuideStepId[]).map(
        (id) => ({
          id,
          title: '',
          state: 'todo',
          optional: false,
          estimate_minutes: 2,
          href: '/x',
        }),
      ),
      done: 0,
      total: 3,
      ready_percent: 0,
      next_step: 'tls',
      complete: false,
      hidden: false,
    },
  }),
}))

describe('NextSteps', () => {
  it('offers a non-admin only the steps they can finish', () => {
    render(<NextSteps />)
    expect(
      screen.getByText('getStarted:steps.first_app.title'),
    ).toBeInTheDocument()
    expect(screen.queryByText('getStarted:steps.tls.title')).toBeNull()
    expect(screen.queryByText('getStarted:steps.connect_node.title')).toBeNull()
  })
})
