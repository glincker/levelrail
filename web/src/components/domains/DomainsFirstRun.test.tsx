import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { DomainsFirstRun } from './DomainsFirstRun'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'cli' }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

describe('DomainsFirstRun CLI help', () => {
  it('shows the command without opening anything', () => {
    const { container } = render(
      <DomainsFirstRun appCount={1} domainCount={0} httpsOff onAdd={vi.fn()} />,
    )
    expect(screen.getByText('guidedEmpty.viaCli')).toBeVisible()
    expect(container.textContent).toContain('domains add web app.example.com')
    expect(container.querySelector('details')).toBeNull()
  })

  it('sets the current step apart from finished steps', () => {
    const { container } = render(
      <DomainsFirstRun appCount={1} domainCount={0} httpsOff onAdd={vi.fn()} />,
    )
    const current = container.querySelector('[aria-current="step"] h2')
    expect(current?.className).toContain('font-semibold')
    const first = container.querySelector('li h2')
    expect(first?.className).toContain('text-muted-foreground')
  })
})
