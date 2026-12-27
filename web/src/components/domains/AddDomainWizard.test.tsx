import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { AddDomainWizard } from './AddDomainWizard'
import {
  classifyDomain,
  normalizeDomainInput,
  suggestDomains,
} from '../../lib/domainWizard'
import attachEn from '../../locales/en/domainAttach.json'
import domainsEn from '../../locales/en/domains.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domains', 'domainAttach'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn, domainAttach: attachEn } },
  interpolation: { escapeValue: false },
})

function res(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderWizard() {
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <Dialog open>
          <DialogContent>
            <AddDomainWizard
              apps={[{ name: 'web' }]}
              claimedBy={new Map([['taken.com', 'other']])}
              onClose={() => undefined}
              onAdvanced={() => undefined}
            />
          </DialogContent>
        </Dialog>
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('domain wizard helpers', () => {
  it('classifies and normalizes what people paste', () => {
    expect(normalizeDomainInput(' HTTPS://Example.com/path ')).toBe(
      'example.com',
    )
    expect(classifyDomain('example.com')).toBe('apex')
    expect(classifyDomain('www.example.com')).toBe('www')
    expect(classifyDomain('app.example.com')).toBe('subdomain')
    expect(classifyDomain('*.example.com')).toBe('wildcard')
    expect(classifyDomain('nope')).toBe('invalid')
    expect(classifyDomain('')).toBe('empty')
  })

  it('suggests free names on domains already in use here', () => {
    const claimed = new Map([
      ['example.com', 'site'],
      ['www.example.com', 'site'],
      ['web.other.org', 'web'],
      ['other.org', 'site'],
    ])
    expect(suggestDomains('web', 'apps.test.dev', claimed)).toEqual([
      'web.apps.test.dev',
      'web.example.com',
    ])
    expect(suggestDomains('', 'apps.test.dev', claimed)).toEqual([])
  })
})

describe('AddDomainWizard', () => {
  beforeEach(() => {
    sessionStorage.clear()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('explains a bad or taken domain in a plain sentence', async () => {
    const user = userEvent.setup()
    renderWizard()
    const box = screen.getByRole('textbox', { name: 'Your domain' })
    await user.type(box, 'nope')
    await user.tab()
    expect(screen.getByText(/does not look like a domain/)).toBeInTheDocument()
    await user.clear(box)
    await user.type(box, 'taken.com')
    await user.tab()
    expect(screen.getByText(/app other already uses/)).toBeInTheDocument()
  })

  it('fills the field from a suggestion and says what will happen', async () => {
    const user = userEvent.setup()
    renderWizard()
    await user.click(screen.getByRole('button', { name: 'web.taken.com' }))
    expect(screen.getByRole('textbox', { name: 'Your domain' })).toHaveValue(
      'web.taken.com',
    )
    expect(screen.getByText(/web\.taken\.com will open web/)).toBeVisible()
  })

  it('adds the domain, moves to step 2 and survives a reload', async () => {
    const fetchMock = vi.fn(
      (_input: RequestInfo | URL, init?: RequestInit): Promise<Response> =>
        Promise.resolve(
          init?.method === 'PATCH'
            ? res({ app: 'web', domains: ['shop.example.com'], changed: true })
            : res({
                domain: 'shop.example.com',
                status: 'not_resolving',
                expected_host: 'srv.example.net',
                dns_provider: 'none',
              }),
        ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    const first = renderWizard()
    await user.type(
      screen.getByRole('textbox', { name: 'Your domain' }),
      'shop.example.com',
    )
    expect(screen.getByText(/subdomain, it needs one record/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => {
      expect(screen.getByText('Point your domain here')).toBeInTheDocument()
    })
    expect(await screen.findByText('srv.example.net')).toBeInTheDocument()
    expect(screen.getByText(/No DNS provider is connected/)).toBeInTheDocument()

    first.unmount()
    renderWizard()
    expect(screen.getByText('Point your domain here')).toBeInTheDocument()
  })

  it('shows the old record before replacing it and refuses a changed plan', async () => {
    const writes: unknown[] = []
    let old = 'A 198.51.100.1'
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method === 'PATCH') return Promise.resolve(res({}))
        if (!url.includes('domains/publish'))
          return Promise.resolve(res({ connected: true, dns_provider: 'none' }))
        const body = JSON.parse(init?.body as string) as { dry_run: boolean }
        if (!body.dry_run) {
          writes.push(body)
          old = 'A 198.51.100.2'
          return Promise.resolve(
            res({ error: 'plan_changed', message: 'changed' }, 409),
          )
        }
        return Promise.resolve(
          res({
            manual: false,
            advice: { recommended: 'tunnel', reason: 'private_address' },
            changes: [{ id: 'dns_record', action: 'replace', detail: old }],
            needs_confirm: ['dns_record'],
            plan_hash: old,
          }),
        )
      }),
    )
    const user = userEvent.setup()
    renderWizard()
    await user.type(
      screen.getByRole('textbox', { name: 'Your domain' }),
      'shop.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByText(/A 198\.51\.100\.1/)).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'Replace and publish' }),
    )
    expect(await screen.findByText(/The plan changed/)).toBeInTheDocument()
    expect(await screen.findByText(/A 198\.51\.100\.2/)).toBeInTheDocument()
    expect(writes).toEqual([
      expect.objectContaining({ overwrite: true, plan_hash: 'A 198.51.100.1' }),
    ])
  })

  it('picks the tunnel behind NAT and lets the user switch to records', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method === 'PATCH') return Promise.resolve(res({}))
        if (url.includes('server-address'))
          return Promise.resolve(res({ behind_nat: true }))
        if (url.includes('domains/publish'))
          return Promise.resolve(
            res({
              manual: false,
              advice: { recommended: 'tunnel', reason: 'private_address' },
              changes: [],
            }),
          )
        return Promise.resolve(res({ connected: true, dns_provider: 'none' }))
      }),
    )
    const user = userEvent.setup()
    renderWizard()
    await user.type(
      screen.getByRole('textbox', { name: 'Your domain' }),
      'shop.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    expect(
      await screen.findByRole('button', { name: 'Publish through tunnel' }),
    ).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'Use DNS records instead' }),
    )
    expect(screen.getByText(/forward ports 80 and 443/)).toBeInTheDocument()
  })

  it('names the DNS host and offers a private tailnet record', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method === 'PATCH') return Promise.resolve(res({}))
        if (url.includes('private-access'))
          return Promise.resolve(
            res({
              detected: true,
              links: [{ kind: 'tailscale', addresses: ['100.101.2.3'] }],
            }),
          )
        return Promise.resolve(
          res({
            dns_provider: 'none',
            nameserver_provider: 'cloudflare',
            zone: 'example.com',
          }),
        )
      }),
    )
    const user = userEvent.setup()
    renderWizard()
    await user.type(
      screen.getByRole('textbox', { name: 'Your domain' }),
      'shop.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    expect(
      await screen.findByText(/example\.com is hosted at Cloudflare/),
    ).toBeInTheDocument()
    await user.click(
      await screen.findByRole('button', {
        name: 'Use a tailnet address',
      }),
    )
    expect(screen.getByText('100.101.2.3')).toBeInTheDocument()
  })
})
