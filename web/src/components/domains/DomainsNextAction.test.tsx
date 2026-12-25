import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { DomainsNextAction } from './DomainsNextAction'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/accessSetup', () => ({
  useAccessSetup: () => ({ data: undefined }),
}))

const base = {
  attention: 0,
  httpsOff: false,
  dashboardSet: true,
  onShowAttention: vi.fn(),
  onSetDashboard: vi.fn(),
}

describe('DomainsNextAction', () => {
  it('renders nothing when nothing needs doing', () => {
    const { container } = render(<DomainsNextAction {...base} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('puts broken domains ahead of HTTPS', () => {
    render(<DomainsNextAction {...base} attention={2} httpsOff />)
    fireEvent.click(screen.getByRole('button', { name: 'next.show' }))
    expect(base.onShowAttention).toHaveBeenCalled()
    expect(screen.queryByText('statusBar.enableHttps')).toBeNull()
  })

  it('asks for a dashboard domain once HTTPS is on', () => {
    render(<DomainsNextAction {...base} dashboardSet={false} />)
    fireEvent.click(screen.getByRole('button', { name: 'dashboardDomain.set' }))
    expect(base.onSetDashboard).toHaveBeenCalled()
  })
})
