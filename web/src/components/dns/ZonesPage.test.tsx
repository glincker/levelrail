import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { dnsZonesQueryOptions } from '../../queries/dns'
import { ZonesPage } from './ZonesPage'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="#">{children}</a>,
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
}))
vi.mock('./ZonesBanner', () => ({ ZonesBanner: () => null }))
vi.mock('../cloudflareSource/ConnectNudge', () => ({
  ConnectNudge: () => null,
}))
vi.mock('../cloudflareSource/lazy', () => ({
  LazyCloudflareBadge: () => null,
  LazySourceFilterBar: () => null,
}))
vi.mock('../dnsLeftovers/lazy', () => ({ LazyDestroyedRecords: () => null }))
vi.mock('../../hooks/useCloudflareSource', () => ({
  useSourceFilter: () => ({
    connected: false,
    source: 'all',
    setSource: vi.fn(),
  }),
  usePendingRefetch: () => false,
}))

const zone = (name: string, ns: string) => ({
  id: name,
  name,
  provider: 'cloudflare',
  name_servers: [ns],
})

describe('ZonesPage filter', () => {
  it('narrows the zones by name or name server', () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })
    qc.setQueryData(dnsZonesQueryOptions('all').queryKey, {
      provider: 'cloudflare',
      providers: ['cloudflare'],
      capabilities: {},
      zones: [
        zone('acme.dev', 'ns1.one.test'),
        zone('shop.io', 'ns1.two.test'),
      ],
    } as never)
    render(
      <QueryClientProvider client={qc}>
        <ZonesPage />
      </QueryClientProvider>,
    )
    const input = screen.getByRole('searchbox')

    fireEvent.change(input, { target: { value: 'two.test' } })
    expect(screen.getByText('shop.io')).toBeTruthy()
    expect(screen.queryByText('acme.dev')).toBeNull()

    fireEvent.change(input, { target: { value: 'nothing' } })
    expect(screen.getByRole('status').textContent).toBe('noMatch')
  })
})
