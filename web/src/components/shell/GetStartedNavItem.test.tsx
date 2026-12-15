import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { GetStartedNavItem } from './GetStartedNavItem'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/hooks/useDemo', () => ({ useIsDemo: () => false }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { done?: number; total?: number }) =>
      key === 'chip.steps' ? `${o?.done} of ${o?.total} steps done` : key,
  }),
}))
vi.mock('../../queries/setupGuide', () => ({
  useSetupGuide: () => ({
    data: {
      steps: [],
      done: 3,
      total: 6,
      ready_percent: 50,
      complete: false,
      hidden: false,
    },
  }),
}))

describe('GetStartedNavItem', () => {
  it('shows a slim bar with the step count', () => {
    render(<GetStartedNavItem />)
    const bar = screen.getByRole('progressbar', { name: '3 of 6 steps done' })
    expect(bar).toHaveAttribute('aria-valuenow', '50')
    expect(screen.getByText('3/6')).toBeInTheDocument()
  })
})
