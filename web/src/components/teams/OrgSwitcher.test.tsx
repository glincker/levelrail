import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { OrgSwitcher } from './OrgSwitcher'
import type { TeamResource } from '../../queries/teams'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

function orgs(names: string[]): TeamResource[] {
  return names.map((name, i) => ({
    id: `o${i}`,
    name,
    default: false,
    role: 'owner',
    member_count: 1,
    created_at: '2026-01-01T00:00:00Z',
  }))
}

function show(list: TeamResource[]) {
  return render(
    <AllI18n>
      <OrgSwitcher teams={list} value="" onChange={vi.fn()} />
    </AllI18n>,
  )
}

describe('OrgSwitcher', () => {
  it('renders nothing with a single org', () => {
    const { container } = show(orgs(['Solo']))
    expect(container).toBeEmptyDOMElement()
  })

  it('filters the list by the search text', () => {
    show(orgs(['Acme', 'Globex', 'Initech']))
    fireEvent.click(screen.getByRole('button', { name: /team/i }))
    fireEvent.change(screen.getByRole('searchbox'), {
      target: { value: 'glo' },
    })
    expect(screen.getByRole('option', { name: /Globex/ })).toBeTruthy()
    expect(screen.queryByRole('option', { name: /Acme/ })).toBeNull()
    expect(screen.queryByRole('option', { name: /Initech/ })).toBeNull()
  })
})
