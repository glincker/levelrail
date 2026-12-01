import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { OrganizationCards } from './OrganizationCards'
import type { OrganizationResource } from '../../types/organization'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    className,
  }: {
    children: ReactNode
    to: string
    className?: string
  }) => (
    <a href={to} className={className}>
      {children}
    </a>
  ),
}))

function orgs(n: number): OrganizationResource[] {
  return Array.from({ length: n }, (_, i) => ({
    id: `o${i}`,
    name: `Org ${i}`,
    created_at: '2026-01-01T00:00:00Z',
  }))
}

function show(list: OrganizationResource[], defaults: string[] = []) {
  return render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <OrganizationCards
          organizations={list}
          projectCounts={{ o0: 2 }}
          defaultIds={new Set(defaults)}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('OrganizationCards', () => {
  it('shows the default badge and project count', () => {
    show(orgs(2), ['o0'])
    expect(screen.getAllByText('Default')).toHaveLength(1)
    expect(screen.getByText('2 projects')).toBeTruthy()
  })

  it('disables delete for the default organization', () => {
    show(orgs(2), ['o0'])
    fireEvent.click(screen.getByRole('button', { name: 'Actions for Org 0' }))
    const item = screen.getByRole('menuitem', { name: /Delete/ })
    expect(item.getAttribute('aria-disabled')).toBe('true')
  })

  it('shows search only above five organizations', () => {
    const { unmount } = show(orgs(5))
    expect(screen.queryByRole('searchbox')).toBeNull()
    unmount()
    show(orgs(6))
    expect(screen.getByRole('searchbox')).toBeTruthy()
  })

  it('renders the empty state with its action', () => {
    render(
      <AllI18n>
        <OrganizationCards
          organizations={[]}
          action={<button>New organization</button>}
        />
      </AllI18n>,
    )
    expect(screen.getByText('No organizations yet')).toBeTruthy()
    expect(screen.getByText('New organization')).toBeTruthy()
  })
})
