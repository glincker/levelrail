import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    search,
  }: {
    children: React.ReactNode
    to: string
    search?: Record<string, string>
  }) => (
    <a href={`${to}?${new URLSearchParams(search).toString()}`}>{children}</a>
  ),
}))
vi.mock('../TemplateLogoTile', () => ({ TemplateLogoTile: () => null }))

import { FinishStep } from './FinishStep'

describe('FinishStep', () => {
  it('offers three starter tiles that open the new-app page on a template', () => {
    render(
      <Wrap>
        <FinishStep />
      </Wrap>,
    )
    const tiles = ['Static site', 'Database', 'Popular'].map((n) =>
      screen.getByRole('link', { name: n }),
    )
    expect(tiles.map((a) => a.getAttribute('href'))).toEqual([
      '/apps/new?deploy=1&template=nginx',
      '/apps/new?deploy=1&template=postgres',
      '/apps/new?deploy=1&template=uptime-kuma',
    ])
  })

  it('offers a sample deploy, a database and an AI tool connection', () => {
    render(
      <Wrap>
        <FinishStep />
      </Wrap>,
    )
    expect(screen.getByRole('button', { name: /sample/i })).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Create a database' }),
    ).toHaveAttribute('href', '/databases?create=1')
    expect(
      screen.getByRole('link', { name: 'Connect your AI tool' }),
    ).toHaveAttribute('href', '/settings/agents?')
  })
})
