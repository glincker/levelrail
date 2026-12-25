import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PreviewDomainCard } from './PreviewDomainCard'
import commonEn from '../../locales/en/common.json'
import dnsProvidersEn from '../../locales/en/dnsProviders.json'
import domainsEn from '../../locales/en/domains.json'
import previewEn from '../../locales/en/previewDomain.json'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import { jsonResponse, stubFetch } from '../../test/proxyTestUtils'
import { createTestQueryClient } from '@/test/testQueryClient'
import type {
  PreviewDomainCheck,
  PreviewDomainSetup,
  PreviewDomainStatus,
} from '../../queries/previewDomain'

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

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['previewDomain', 'domains', 'dnsProviders', 'common'],
  defaultNS: 'previewDomain',
  resources: {
    en: {
      previewDomain: previewEn,
      domains: domainsEn,
      dnsProviders: dnsProvidersEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

const BASE = '/api/v1/settings/previews/domain'
const ME = 'ops@example.com'

function users(abilities: string[]) {
  return [
    {
      id: 'u1',
      email: ME,
      display_name: 'Ops',
      has_password: true,
      providers: [],
      abilities,
    },
  ]
}

function status(over: Partial<PreviewDomainStatus> = {}): PreviewDomainStatus {
  return {
    domain: '',
    enabled: false,
    zone_found: false,
    wildcard_record: false,
    certificate: 'not_applicable',
    private_target: false,
    private_ip_mode: 'warn',
    next_actions: [],
    ...over,
  }
}

function enabled(over: Partial<PreviewDomainStatus> = {}) {
  return status({
    domain: 'preview.example.com',
    enabled: true,
    zone_found: true,
    zone: 'example.com',
    wildcard_record: true,
    record_value: '203.0.113.9',
    certificate: 'ok',
    ...over,
  })
}

const okCheck: PreviewDomainCheck = {
  domain: 'preview.example.com',
  provider: 'cloudflare',
  zone: 'example.com',
  ok: true,
  steps: [
    { id: 'credential', status: 'ok', reason: 'connected' },
    { id: 'dns_edit', status: 'ok', reason: 'writable' },
  ],
}

function plan(over: Partial<PreviewDomainSetup['dns']> = {}) {
  return {
    dry_run: true,
    enabled: false,
    domain: 'preview.example.com',
    zone: 'example.com',
    dns: {
      domain: '*.preview.example.com',
      dns: 'preview',
      planned: 'created',
      record: {
        name: '*.preview.example.com',
        type: 'A',
        value: '203.0.113.9',
        ttl_seconds: 300,
      },
      ...over,
    },
  } satisfies PreviewDomainSetup
}

function setupBodies(fetchMock: ReturnType<typeof stubFetch>) {
  return fetchMock.mock.calls
    .filter(([url, init]) => url === `${BASE}/setup` && init?.method === 'POST')
    .map(
      ([, init]) => JSON.parse(init?.body as string) as Record<string, unknown>,
    )
}

function renderCard() {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <PreviewDomainCard />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const common = {
  'GET /api/v1/dns/zone': () =>
    jsonResponse({
      domain: 'x',
      provider: 'cloudflare',
      configured: true,
      found: true,
      zone: 'example.com',
    }),
  'GET /api/v1/settings/runtime': () =>
    jsonResponse({
      settings: [{ key: 'previews.domain_name_style', value: 'branch' }],
      restart: { supported: false, pending_restart: false },
    }),
}

describe('PreviewDomainCard', () => {
  beforeEach(() => {
    setStoredUsername(ME)
  })
  afterEach(() => {
    clearStoredUsername()
    vi.unstubAllGlobals()
  })

  it('off with no credential points to the DNS providers page', async () => {
    stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(status()),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      'GET /api/v1/settings/domain-automation': () =>
        jsonResponse({ dns_provider: 'none' }),
    })
    renderCard()
    const link = await screen.findByRole('link', { name: 'Open DNS providers' })
    expect(link).toHaveAttribute('href', '/settings/platform/dns-providers')
    expect(screen.getByText('Connect Cloudflare or Route53')).toBeVisible()
  })

  it('a failed check step shows its reason and next action', async () => {
    const user = userEvent.setup()
    stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(status()),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      'GET /api/v1/settings/domain-automation': () =>
        jsonResponse({ dns_provider: 'cloudflare' }),
      [`POST ${BASE}/check`]: () =>
        jsonResponse({
          domain: 'preview.example.com',
          ok: false,
          steps: [
            { id: 'credential', status: 'ok', reason: 'connected' },
            {
              id: 'token',
              status: 'failed',
              reason: 'the token was rejected',
              next_action: 'create a new token',
            },
            {
              id: 'zones',
              status: 'skipped',
              reason: 'the token check failed',
            },
          ],
        } satisfies PreviewDomainCheck),
    })
    renderCard()
    await user.type(
      await screen.findByLabelText('Preview domain'),
      'preview.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Check connection' }))
    expect(await screen.findByText('the token was rejected')).toBeVisible()
    expect(screen.getByText('Next: create a new token')).toBeVisible()
    expect(screen.getByText('Failed')).toBeVisible()
  })

  it('shows a dry run and then confirms with confirm true', async () => {
    const user = userEvent.setup()
    const fetchMock = stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(status()),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      'GET /api/v1/settings/domain-automation': () =>
        jsonResponse({ dns_provider: 'cloudflare' }),
      [`POST ${BASE}/check`]: () => jsonResponse(okCheck),
      [`POST ${BASE}/setup`]: () => jsonResponse(plan()),
    })
    renderCard()
    await user.type(
      await screen.findByLabelText('Preview domain'),
      'preview.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Check connection' }))
    await user.click(
      await screen.findByRole('button', {
        name: 'Use example.com for previews',
      }),
    )
    expect(
      await screen.findByText('A *.preview.example.com points to 203.0.113.9'),
    ).toBeVisible()
    expect(setupBodies(fetchMock)).toEqual([
      { domain: 'preview.example.com', confirm: false, replace: false },
    ])
    await user.click(
      screen.getByRole('button', { name: 'Create it and turn on previews' }),
    )
    await waitFor(() => {
      expect(setupBodies(fetchMock)).toHaveLength(2)
    })
    expect(setupBodies(fetchMock)[1]).toMatchObject({ confirm: true })
  })

  it('a 409 conflict shows the existing record and an explicit replace', async () => {
    const user = userEvent.setup()
    const fetchMock = stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(status()),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      'GET /api/v1/settings/domain-automation': () =>
        jsonResponse({ dns_provider: 'cloudflare' }),
      [`POST ${BASE}/check`]: () => jsonResponse(okCheck),
      [`POST ${BASE}/setup`]: () =>
        jsonResponse(
          plan({
            planned: 'conflict',
            replaced: [
              {
                name: '*.preview.example.com',
                type: 'A',
                value: '198.51.100.1',
                ttl_seconds: 300,
              },
            ],
          }),
          409,
        ),
    })
    renderCard()
    await user.type(
      await screen.findByLabelText('Preview domain'),
      'preview.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Check connection' }))
    await user.click(
      await screen.findByRole('button', {
        name: 'Use example.com for previews',
      }),
    )
    expect(
      await screen.findByText(
        'Existing: A *.preview.example.com points to 198.51.100.1',
      ),
    ).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Replace it' }))
    await waitFor(() => {
      expect(setupBodies(fetchMock)).toHaveLength(2)
    })
    expect(setupBodies(fetchMock)[1]).toMatchObject({
      confirm: true,
      replace: true,
    })
  })

  it('on with a failing certificate and a private target warns', async () => {
    stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () =>
        jsonResponse(
          enabled({
            certificate: 'failing',
            private_target: true,
            record_value: '10.0.0.5',
            next_actions: ['check the DNS credential'],
            next_steps: [
              { id: 'retry_certificate', action: 'check the DNS credential' },
            ],
          }),
        ),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
    })
    renderCard()
    expect(await screen.findByText('Failing')).toBeVisible()
    expect(screen.getByText(/points at a private address/)).toBeVisible()
    expect(screen.getByRole('button', { name: 'Check again' })).toBeEnabled()
    await waitFor(() => {
      expect(screen.getByLabelText('Name style')).toHaveValue('branch')
    })
    expect(
      screen.getByText('myapp-feature-login.preview.example.com'),
    ).toBeVisible()
  })

  it('a missing wildcard is one button that confirms setup', async () => {
    const user = userEvent.setup()
    const fetchMock = stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () =>
        jsonResponse(
          enabled({
            wildcard_record: false,
            next_steps: [{ id: 'create_wildcard', action: 'run setup' }],
          }),
        ),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      [`POST ${BASE}/setup`]: () => jsonResponse(plan()),
    })
    renderCard()
    await user.click(
      await screen.findByRole('button', { name: 'Create the wildcard record' }),
    )
    await waitFor(() => {
      expect(setupBodies(fetchMock)).toEqual([
        { domain: 'preview.example.com', confirm: true, replace: false },
      ])
    })
  })

  it('turn off asks first, then deletes', async () => {
    const user = userEvent.setup()
    const fetchMock = stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(enabled()),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
      [`DELETE ${BASE}`]: () => jsonResponse({ disabled: true, removed: [] }),
    })
    renderCard()
    await user.click(await screen.findByRole('button', { name: 'Turn off' }))
    expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'DELETE')).toBe(
      false,
    )
    const dialog = await screen.findByRole('dialog')
    const confirm = Array.from(dialog.querySelectorAll('button')).find(
      (b) => b.textContent === 'Turn off',
    )
    expect(confirm).toBeDefined()
    await user.click(confirm as HTMLElement)
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'DELETE')).toBe(
        true,
      )
    })
  })

  it('read-only role sees the state with actions disabled', async () => {
    stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse(enabled()),
      'GET /api/v1/users': () => jsonResponse(users(['read'])),
    })
    renderCard()
    expect(
      await screen.findByRole('button', { name: 'Turn off' }),
    ).toBeDisabled()
    expect(screen.getByLabelText('Name style')).toBeDisabled()
    expect(
      screen.getByText(
        'Only an account with the root ability can change the preview domain.',
      ),
    ).toBeVisible()
  })

  it('shows an error state with retry when status fails', async () => {
    stubFetch({
      ...common,
      [`GET ${BASE}/status`]: () => jsonResponse({ error: 'boom' }, 500),
      'GET /api/v1/users': () => jsonResponse(users(['root'])),
    })
    renderCard()
    expect(
      await screen.findByText('Could not load the preview domain status.'),
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeVisible()
  })
})
