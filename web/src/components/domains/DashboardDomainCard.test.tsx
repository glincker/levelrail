import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { dashboardUrlKey } from '../../queries/dashboardUrl'
import { ingressSettingsKeys } from '../../queries/domains'
import { filterPlatformSettings } from '../../lib/platformSettingsIndex'
import { DashboardDomainCard } from './DashboardDomainCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

function renderCard(primary: string, dashboardUrl = '') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(ingressSettingsKeys.all, {
    primary_domain: primary,
    acme_enabled: false,
  })
  client.setQueryData(dashboardUrlKey, { dashboard_url: dashboardUrl })
  render(
    <QueryClientProvider client={client}>
      <DashboardDomainCard />
    </QueryClientProvider>,
  )
}

describe('DashboardDomainCard', () => {
  it('offers setup while no domain is set', () => {
    renderCard('')
    expect(screen.getByText('dashboardDomain.notSet')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'dashboardDomain.set' }),
    ).toBeInTheDocument()
  })

  it('shows one row with the domain once set', () => {
    renderCard('panel.example.com')
    expect(screen.getByText('panel.example.com')).toBeInTheDocument()
    expect(screen.queryByText('dashboardDomain.notSet')).not.toBeInTheDocument()
  })

  it('counts a tunnel-saved dashboard URL as set', () => {
    renderCard('', 'https://dash.example.com')
    expect(screen.getByText('https://dash.example.com')).toBeInTheDocument()
    expect(screen.queryByText('dashboardDomain.notSet')).not.toBeInTheDocument()
  })

  it('is found by control panel wording', () => {
    const hits = filterPlatformSettings('control panel url', () => ({
      title: '',
      description: '',
    }))
    expect(hits.map((h) => h.id)).toContain('dashboardUrl')
  })
})
