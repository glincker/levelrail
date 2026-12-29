import { render, screen } from '@testing-library/react'
import type { ComponentType } from 'react'
import { describe, expect, it, vi } from 'vitest'

const search = vi.hoisted((): { current: { domain?: string } } => ({
  current: {},
}))

vi.mock('@tanstack/react-router', () => ({
  createFileRoute: () => (options: object) => ({
    ...options,
    useParams: () => ({ name: 'web' }),
    useSearch: () => search.current,
  }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('../../../components/golive/GoLiveChecklist', () => ({
  GoLiveChecklist: () => null,
}))
vi.mock('../../../components/domains/DomainUptimeCard', () => ({
  DomainUptimeCard: ({ domain }: { domain: string }) => <p>watch {domain}</p>,
}))

import { Route } from './go-live'

const Page = (Route as unknown as { component: ComponentType }).component

describe('go-live page uptime', () => {
  it('offers to watch a set domain', () => {
    search.current = { domain: 'a.example.com' }
    render(<Page />)
    expect(screen.getByText('watch a.example.com')).toBeInTheDocument()
  })

  it('shows nothing without a domain', () => {
    search.current = {}
    render(<Page />)
    expect(screen.queryByText(/watch/)).not.toBeInTheDocument()
  })
})
