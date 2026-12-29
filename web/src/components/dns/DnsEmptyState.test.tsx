import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DnsEmptyState from './DnsEmptyState'

const jsonResponse = (body: unknown) =>
  ({ ok: true, status: 200, json: () => Promise.resolve(body) }) as Response

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { provider?: string }) =>
      o?.provider ? `${key}:${o.provider}` : key,
  }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
  useNavigate: () => vi.fn(),
}))
vi.mock('../platform/dns-providers/useProviderStates', () => ({
  useProviderStates: () => ({ states: {}, loading: false }),
}))
vi.mock('../platform/dns-providers/ProviderSheet', () => ({
  ProviderSheet: ({ id }: { id: string | null }) =>
    id ? <div data-testid="sheet">{id}</div> : null,
}))

function renderEmpty(kind: 'noDomains' | 'noProvider' | 'noZones') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <DnsEmptyState
        kind={kind}
        zones={[]}
        firstDomain="shop.example.com"
        refetchZones={() => Promise.resolve([])}
      />
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('DnsEmptyState', () => {
  it('opens the connect sheet in place from a provider tile', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({}))),
    )
    renderEmpty('noProvider')
    const tiles = screen.getByRole('list', {
      name: 'emptyState.providersLabel',
    })
    expect(tiles.querySelectorAll('button')).toHaveLength(7)
    fireEvent.click(
      screen.getByRole('button', {
        name: 'emptyState.connectProvider:providers.route53',
      }),
    )
    expect(screen.getByTestId('sheet')).toHaveTextContent('route53')
  })

  it('hides provider tiles once a provider is connected', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({}))),
    )
    renderEmpty('noZones')
    expect(
      screen.queryByRole('list', { name: 'emptyState.providersLabel' }),
    ).toBeNull()
  })

  it('lists the records to add for the prefilled domain', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        jsonResponse({
          records: [{ type: 'A', name: 'shop', value: '203.0.113.7' }],
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderEmpty('noDomains')
    expect(await screen.findByText('203.0.113.7')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/system/server-address?domain=shop.example.com',
      { signal: expect.any(AbortSignal) as AbortSignal },
    )
  })

  it('shows the hosted-elsewhere records form without opening anything', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({}))),
    )
    const { container } = renderEmpty('noProvider')
    expect(
      screen.getByRole('button', { name: 'emptyState.elsewhere.show' }),
    ).toBeVisible()
    expect(container.querySelector('details')).toBeNull()
  })
})
