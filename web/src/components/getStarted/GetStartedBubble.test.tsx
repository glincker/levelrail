import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { GetStartedBubble } from './GetStartedBubble'
import { setBubbleHidden } from '../../lib/getStartedBubble'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/hooks/useDemo', () => ({ useIsDemo: () => false }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../../hooks/useAuthUsername', () => ({ useAuthUsername: () => 'ops' }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { done?: number; total?: number }) =>
      key === 'chip.steps' ? `${o?.done} of ${o?.total} steps done` : key,
  }),
}))
vi.mock('../../queries/setupGuide', () => ({
  useSetupGuide: () => ({
    data: {
      steps: [
        {
          id: 'first_app',
          title: '',
          state: 'done',
          optional: false,
          estimate_minutes: 2,
          href: '/apps',
        },
        {
          id: 'app_domain',
          title: '',
          state: 'todo',
          optional: false,
          estimate_minutes: 2,
          href: '/domains',
        },
        {
          id: 'tls',
          title: '',
          state: 'todo',
          optional: false,
          estimate_minutes: 2,
          href: '/tls',
        },
      ],
      done: 1,
      total: 3,
      ready_percent: 33,
      next_step: 'app_domain',
      complete: false,
      hidden: false,
    },
  }),
}))

describe('GetStartedBubble', () => {
  beforeEach(() => {
    setBubbleHidden('ops', false)
  })

  it('opens the grouped checklist and hides for this user on dismiss', () => {
    render(<GetStartedBubble />)
    const launcher = screen.getByRole('button', {
      name: 'nav.label. 1 of 3 steps done',
    })
    expect(launcher).toHaveTextContent('1/3')
    fireEvent.click(launcher)
    expect(screen.getByText('summary.essentialTitle')).toBeInTheDocument()
    expect(screen.getByText('more.title')).toBeInTheDocument()
    expect(screen.getByText('steps.app_domain.cta')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'actions.hide' }))
    expect(screen.queryByTestId('get-started-bubble')).toBeNull()
    expect(localStorage.getItem('get-started-bubble:hidden:ops')).toBe('1')
  })
})
