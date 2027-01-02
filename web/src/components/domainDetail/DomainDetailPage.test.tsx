import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DomainDetailPage from './DomainDetailPage'
import { healthItems } from '../../lib/domainDetailChecks'
import type { DomainDetail } from '../../types/domainDetail'
import en from '../../locales/en/domainDetail.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/x">{children}</a>,
  Navigate: ({ search }: { search: { app: string } }) => (
    <p>navigate:{search.app}</p>
  ),
}))
vi.mock('../cloudflareHub/zonePicker/ZoneFavicon', () => ({
  ZoneFavicon: () => null,
}))
vi.mock('../cloudflareHub/tabs/SecurityTab', () => ({
  SecurityForm: () => <p>security-form-stub</p>,
}))
vi.mock('../cloudflareHub/dns/RecordSheet', () => ({ RecordSheet: () => null }))
vi.mock('../cloudflareHub/dns/DeleteSheet', () => ({ DeleteSheet: () => null }))
vi.mock('../../queries/cloudflareSecurity', () => ({
  useZoneSecurity: () => ({ data: undefined }),
}))
vi.mock('../../queries/cloudflareGrants', () => ({
  useCloudflareCan: () => false,
}))
vi.mock('../../queries/cloudflareDnsEditor', () => ({
  useDnsRecords: () => ({ data: { items: [] } }),
}))
vi.mock('../domainAttach/DomainAttachActions', () => ({
  DomainAttachButton: () => null,
  DetachHost: () => null,
}))
vi.mock('../domains/RenewCertButton', () => ({
  RenewCertButton: () => <button type="button">renew-stub</button>,
}))
vi.mock('../brand/BrandBadge', () => ({ BrandBadge: () => null }))
vi.mock('../brand/CertBadges', () => ({ CertTypeBadge: () => null }))
vi.mock('../../queries/cloudflareInventory', () => ({
  useStartSync: () => ({ mutate: vi.fn(), isPending: false }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['domainDetail'],
  defaultNS: 'domainDetail',
  resources: { en: { domainDetail: en } },
})

function base(over: Partial<DomainDetail> = {}): DomainDetail {
  return {
    hostname: 'shop.example.com',
    apex: 'example.com',
    source: 'both',
    app: {
      id: 'a1',
      name: 'shop',
      url: 'https://shop.example.com',
      target: 'web:3000',
    },
    certificate: null,
    health: {
      reachable: { ok: true, latency_ms: 42 },
      https: { ok: true },
      dns_resolves: { ok: true },
    },
    activity: [],
    checks: [],
    meta: { cached: true, stale: false, age_seconds: 1, pending: false },
    ...over,
  }
}

function mount(
  payload: unknown,
  status = 200,
  tab?: 'dns',
  routes: { domain: string }[] = [],
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url === '/api/v1/domains/standalone'
          ? new Response(JSON.stringify(routes))
          : new Response(JSON.stringify(payload), { status }),
      ),
    ),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retryDelay: 1 } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <DomainDetailPage hostname="shop.example.com" tab={tab} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('DomainDetailPage', () => {
  it('hides Cloudflare sections for null or missing keys and shows the pending chip', async () => {
    mount(
      base({
        cloudflare: null,
        dns: null,
        security: null,
        analytics: null,
        meta: { cached: false, stale: false, age_seconds: 0, pending: true },
      }),
    )
    await screen.findByText('Loading Cloudflare data')
    expect(screen.queryByText('DNS records')).toBeNull()
    expect(screen.queryByText('Security')).toBeNull()
    expect(screen.queryByText('Zone traffic')).toBeNull()
    expect(await screen.findByText('Routing')).toBeTruthy()
    expect(screen.queryByText(/Needs attention/)).toBeNull()
  })

  it('lists failing checks in a needs attention card', async () => {
    mount(
      base({
        checks: [{ id: 'dns_drift', status: 'warn', message: 'DNS drifted' }],
      }),
    )
    await screen.findByText('Needs attention (1)')
    expect(screen.getByText('DNS records have changed')).toBeTruthy()
  })

  it('folds repeated DNS names into one expandable group', async () => {
    const rec = (id: string, content: string) => ({
      id,
      type: 'TXT',
      name: '_vercel.example.com',
      content,
      source: 'cloudflare',
      managed_by: 'cloudflare',
      proxied: false,
      ttl: 1,
      drift: false,
    })
    mount(
      base({
        dns: { records: [rec('1', 'one'), rec('2', 'two'), rec('3', 'three')] },
      }),
      200,
      'dns',
    )
    await screen.findByText('3 records')
    expect(screen.queryByText('two')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /Show records for/ }))
    expect(screen.getByText('two')).toBeTruthy()
  })

  it('renders present sections', async () => {
    mount(
      base({
        security: {
          ssl: 'full',
          always_https: true,
          min_tls: '1.2',
          hsts: false,
        },
      }),
    )
    await screen.findByText('Minimum TLS')
    expect(screen.getByRole('heading', { name: 'Security' })).toBeTruthy()
  })

  it('retries a pending 404 instead of showing not found', async () => {
    mount({ error: 'domain_not_found', pending: true }, 404)
    await new Promise((r) => setTimeout(r, 30))
    expect(screen.queryByText(/was not found/)).toBeNull()
  })

  it('ends in not found when a pending 404 never resolves', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    mount({ error: 'domain_not_found', pending: true }, 404)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(
      await screen.findByText('shop.example.com was not found'),
    ).toBeTruthy()
    expect(screen.getByRole('button')).toBeTruthy()
  })

  it('sends a direct route host to its route page', async () => {
    mount({ error: 'domain_not_found', pending: true }, 404, undefined, [
      { domain: 'Shop.Example.com' },
    ])
    expect(await screen.findByText('navigate:_standalone')).toBeTruthy()
  })

  it('shows a calm not found state for a final 404', async () => {
    mount({ error: 'domain_not_found', pending: false }, 404)
    await waitFor(() =>
      expect(screen.getByText('shop.example.com was not found')).toBeTruthy(),
    )
  })
})

describe('healthItems', () => {
  it('maps checks to dots with their fix check and shows checking before a probe', () => {
    const items = healthItems(
      base({
        health: null,
        checks: [
          { id: 'dns_drift', status: 'warn', message: 'drift' },
          { id: 'unreachable', status: 'fail', message: 'down' },
        ],
      }),
    )
    const byKey = Object.fromEntries(items.map((i) => [i.key, i]))
    expect(byKey.dns?.state).toBe('checking')
    expect(byKey.reachable?.state).toBe('fail')
    expect(byKey.reachable?.check?.id).toBe('unreachable')
    expect(byKey.drift?.state).toBe('warn')
  })
})
