import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainsTable } from './DomainsTable'
import domainsEn from '../locales/en/domains.json'
import httpsEn from '../locales/en/https.json'
import type { Domain } from '../queries/domains'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domains', 'https'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn, https: httpsEn } },
  interpolation: { escapeValue: false },
})

function makeDomain(over: Partial<Domain> = {}): Domain {
  return {
    domain: 'app.example.com',
    service_name: 'web',
    waf_enabled: false,
    has_redirect: false,
    maintenance_enabled: false,
    has_basic_auth: false,
    ...over,
  }
}

function renderWithFetch(domain: Domain, dns: Record<string, unknown>) {
  const fetchMock = vi.fn((input: string) => {
    const url = input
    if (url.includes('/check') || url.includes('/dns-check')) {
      return Promise.resolve(
        new Response(JSON.stringify(dns), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }
    return new Promise<Response>(() => undefined)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <DomainsTable
          domains={[domain]}
          certByDomain={new Map()}
          appCount={1}
          onAdd={() => undefined}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return fetchMock
}

describe('DomainsTable DNS rows', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('uses the app independent check for a row with no app', async () => {
    const fetchMock = renderWithFetch(makeDomain({ service_name: '' }), {
      domain: 'app.example.com',
      resolved: false,
      status: 'not_resolving',
    })
    expect(
      await screen.findByRole('button', { name: /Diagnose/ }),
    ).toBeInTheDocument()
    const urls = fetchMock.mock.calls.map(([u]) => u)
    expect(
      urls.some((u) => u.includes('/api/v1/domains/app.example.com/dns-check')),
    ).toBe(true)
    expect(urls.filter((u) => u.includes('apps//'))).toEqual([])
  })

  it('puts the DNS fix before the certificate failure hint', async () => {
    renderWithFetch(
      makeDomain({
        acme_failure: {
          error: 'boom',
          renewal: false,
          at: '2026-01-01T00:00:00Z',
          reason: 'x',
          action: 'check_logs',
        },
      }),
      { domain: 'app.example.com', resolved: false, status: 'not_resolving' },
    )
    await waitFor(() => {
      expect(
        screen.getByText(domainsEn.page.dns.notResolvingHint),
      ).toBeInTheDocument()
    })
    expect(
      screen.queryByText(domainsEn.acme.action.check_logs),
    ).not.toBeInTheDocument()
  })

  it('opens diagnosis in a dialog, not inside the cell', async () => {
    renderWithFetch(makeDomain(), {
      domain: 'app.example.com',
      resolved: false,
      status: 'not_resolving',
    })
    const button = await screen.findByRole('button', { name: /Diagnose/ })
    expect(button).toHaveAttribute('aria-haspopup', 'dialog')
  })
})
