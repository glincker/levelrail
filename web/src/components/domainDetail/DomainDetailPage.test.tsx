import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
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
}))
vi.mock('../cloudflareHub/zonePicker/ZoneFavicon', () => ({
  ZoneFavicon: () => null,
}))
vi.mock('../cloudflareSource/CloudflareBadge', () => ({
  CloudflareBadge: () => null,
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

function mount(payload: unknown, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(payload), { status })),
    ),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retryDelay: 1 } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <DomainDetailPage hostname="shop.example.com" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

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
    expect(screen.getByText('Routing')).toBeTruthy()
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
    await screen.findByText('Security')
    expect(screen.getByText('Minimum TLS')).toBeTruthy()
  })

  it('retries a pending 404 instead of showing not found', async () => {
    mount({ error: 'domain_not_found', pending: true }, 404)
    await new Promise((r) => setTimeout(r, 30))
    expect(screen.queryByText(/was not found/)).toBeNull()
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
