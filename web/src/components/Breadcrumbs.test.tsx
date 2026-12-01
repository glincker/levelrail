import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { Breadcrumbs } from './Breadcrumbs'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children: ReactNode
    to: string
    'aria-label'?: string
  }) => (
    <a href={to} aria-label={rest['aria-label']}>
      {children}
    </a>
  ),
}))

describe('Breadcrumbs on an organization page', () => {
  it('reads Settings > Organizations > name with links', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <Breadcrumbs organizationId="o1" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      screen.getByRole('link', { name: 'Settings' }).getAttribute('href'),
    ).toBe('/settings')
    expect(
      screen.getByRole('link', { name: 'Organizations' }).getAttribute('href'),
    ).toBe('/settings/organizations')
    expect(screen.getByText('o1').getAttribute('aria-current')).toBe('page')
    vi.unstubAllGlobals()
  })
})
