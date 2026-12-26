import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DomainReachCell } from './DomainReachCell'
import type { Domain } from '../../queries/domains'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
  }: { children?: ReactNode } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href="#fix">{children}</a>
  ),
}))

const row = (extra: Partial<Domain>) =>
  ({ domain: 'a.example.com', service_name: 'web', ...extra }) as Domain

describe('DomainReachCell', () => {
  it.each(['stopped', 'not_resolving', 'not_routed', 'held_back'] as const)(
    'explains %s with an action',
    (reason) => {
      render(<DomainReachCell domain={row({ reachable_reason: reason })} />)
      expect(screen.getByText(`page.reach.${reason}.text`)).toBeInTheDocument()
      expect(screen.getByRole('link')).toHaveTextContent(
        `page.reach.${reason}.action`,
      )
    },
  )

  it('links to the reachable URL', () => {
    render(
      <DomainReachCell
        domain={row({ reachable_url: 'https://a.example.com:8443' })}
      />,
    )
    expect(screen.getByRole('link')).toHaveAttribute(
      'href',
      'https://a.example.com:8443',
    )
  })
})
