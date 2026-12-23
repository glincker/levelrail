import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AddDomainsDialog } from './AddDomainsDialog'
import domainsEn from '../locales/en/domains.json'
import httpsEn from '../locales/en/https.json'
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

// The button has its own state tests; here we only check where it is mounted.
vi.mock('./platform/DomainConnectButton', () => ({
  DomainConnectButton: ({ domain, kind }: { domain: string; kind: string }) => (
    <div data-testid="domain-connect">{`${kind}:${domain}`}</div>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domains', 'https'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn, https: httpsEn } },
  interpolation: { escapeValue: false },
})

function res(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderDialog(claimed: Record<string, string> = {}) {
  const queryClient = createTestQueryClient()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={queryClient}>
        <AddDomainsDialog
          open
          onOpenChange={() => undefined}
          apps={[{ name: 'web' }]}
          claimedBy={new Map(Object.entries(claimed))}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('AddDomainsDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the ready count live and line errors only after blur', async () => {
    const user = userEvent.setup()
    renderDialog({ 'taken.com': 'web' })
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    const box = screen.getByRole('textbox', { name: 'Domains' })
    await user.click(box)
    await user.paste('a.com, b.com\nA.com nope taken.com')
    expect(screen.getByText('2 domains ready to add')).toBeInTheDocument()
    expect(box).not.toHaveAttribute('aria-invalid', 'true')
    await user.tab()
    expect(box).toHaveAttribute('aria-invalid', 'true')
    expect(box.getAttribute('aria-describedby')).toContain(
      screen
        .getByText('Not a valid hostname')
        .closest('[data-slot=field-error]')?.id ?? 'missing',
    )
    expect(screen.getByText('nope')).toBeInTheDocument()
    expect(screen.getByText('Not a valid hostname')).toBeInTheDocument()
    expect(screen.getByText('Duplicate')).toBeInTheDocument()
    expect(screen.getByText('Already added to this app')).toBeInTheDocument()
  })

  it('blocks submit with bad lines and focuses the field', async () => {
    const fetchMock = vi.fn<typeof fetch>(() => Promise.resolve(res({})))
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    const box = screen.getByRole('textbox', { name: 'Domains' })
    await user.click(box)
    await user.paste('ok.com nope')
    await user.click(screen.getByRole('button', { name: 'Add 1 domain' }))
    expect(box).toHaveFocus()
    expect(screen.getByText('Not a valid hostname')).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'PATCH'),
    ).toHaveLength(0)
  })

  it('adds each domain on its own and keeps going after a failure', async () => {
    const fetchMock = vi.fn(
      (_input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        if (init?.method === 'PATCH') {
          const body = JSON.parse(init.body as string) as { add: string[] }
          return Promise.resolve(
            body.add[0] === 'bad.com'
              ? res({ error: { message: 'domain already in use' } }, 409)
              : res({ app: 'web', domains: body.add, changed: true }),
          )
        }
        return Promise.resolve(
          res({ domain: 'x', status: 'not_resolving', resolved: false }),
        )
      },
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    await user.click(screen.getByRole('textbox', { name: 'Domains' }))
    await user.paste('ok.com, bad.com, fine.com')
    await user.click(screen.getByRole('button', { name: 'Add 3 domains' }))

    await waitFor(() => {
      expect(screen.getByText('2 added, 1 not added.')).toBeInTheDocument()
    })
    const patches = fetchMock.mock.calls.filter(
      ([, init]) => init?.method === 'PATCH',
    )
    expect(patches).toHaveLength(3)
    expect(screen.getByText('bad.com')).toBeInTheDocument()
    expect(
      screen.getAllByTestId('domain-connect').map((el) => el.textContent),
    ).toEqual(['app:ok.com', 'app:fine.com'])
    expect(
      screen.getByRole('button', { name: 'Retry failed' }),
    ).toBeInTheDocument()
  })

  it('retries only the failed rows', async () => {
    let badCalls = 0
    const fetchMock = vi.fn(
      (_input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        if (init?.method === 'PATCH') {
          const body = JSON.parse(init.body as string) as { add: string[] }
          if (body.add[0] === 'bad.com' && badCalls++ === 0) {
            return Promise.resolve(res({ error: { message: 'boom' } }, 500))
          }
          return Promise.resolve(
            res({ app: 'web', domains: body.add, changed: true }),
          )
        }
        return Promise.resolve(
          res({ domain: 'x', status: 'not_resolving', resolved: false }),
        )
      },
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    await user.click(screen.getByRole('textbox', { name: 'Domains' }))
    await user.paste('ok.com bad.com')
    await user.click(screen.getByRole('button', { name: 'Add 2 domains' }))
    await user.click(
      await screen.findByRole('button', { name: 'Retry failed' }),
    )
    await waitFor(() => {
      expect(screen.getByText('2 added, 0 not added.')).toBeInTheDocument()
    })
    const adds = fetchMock.mock.calls
      .filter(([, init]) => init?.method === 'PATCH')
      .map(
        ([, init]) =>
          (JSON.parse(init?.body as string) as { add: string[] }).add[0],
      )
    expect(adds).toEqual(['ok.com', 'bad.com', 'bad.com'])
  })

  it('adds the prefilled generated subdomain with one click', async () => {
    const fetchMock = vi.fn(
      (_input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        if (init?.method === 'PATCH') {
          const body = JSON.parse(init.body as string) as { add: string[] }
          return Promise.resolve(
            res({ app: 'web', domains: body.add, changed: true }),
          )
        }
        return Promise.resolve(res({ apps_base_domain: 'apps.example.com' }))
      },
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderDialog()
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: /domain/i })).toHaveValue(
        'web.apps.example.com',
      )
    })
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.filter(([, init]) => init?.method === 'PATCH'),
      ).toHaveLength(1)
    })
    const patch = fetchMock.mock.calls.find(
      ([, init]) => init?.method === 'PATCH',
    )
    expect(JSON.parse(patch?.[1]?.body as string)).toEqual({
      add: ['web.apps.example.com'],
    })
  })
})

type CheckFixture = {
  status?: string
  proxy_certificate?: { status: string; not_after: string }
}

function stubRowFetch(check: CheckFixture) {
  const fetchMock = vi.fn(
    (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url =
        typeof input === 'string'
          ? input
          : input instanceof URL
            ? input.href
            : input.url
      if (init?.method === 'PATCH') {
        const body = JSON.parse(init.body as string) as { add: string[] }
        return Promise.resolve(
          res({ app: 'web', domains: body.add, changed: true }),
        )
      }
      if (url.includes('/check?')) {
        return Promise.resolve(
          res({ domain: 'web.apps.example.com', resolved: true, ...check }),
        )
      }
      return Promise.resolve(res({ apps_base_domain: 'apps.example.com' }))
    },
  )
  vi.stubGlobal('fetch', fetchMock)
}

async function openRowMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(
    await screen.findByRole('button', {
      name: 'Actions for web.apps.example.com',
    }),
  )
  return screen.findAllByRole('menuitem')
}

describe('AddDomainsDialog row next step', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  async function submitPrefilled(user: ReturnType<typeof userEvent.setup>) {
    await user.click(await screen.findByRole('button', { name: /^Advanced/ }))
    await user.type(
      screen.getByRole('textbox', { name: 'Domains' }),
      'web.apps.example.com',
    )
    await user.click(screen.getByRole('button', { name: 'Add 1 domain' }))
  }

  it('leads with Diagnose when DNS is not connected', async () => {
    stubRowFetch({ status: 'propagating' })
    const user = userEvent.setup()
    renderDialog()
    await submitPrefilled(user)
    expect(
      await screen.findByRole('button', { name: 'Diagnose' }),
    ).toBeInTheDocument()
    const items = (await openRowMenu(user)).map((el) => el.textContent)
    expect(items).toEqual(['Show record', 'Get a real certificate'])
  })

  it('leads with the certificate when DNS is ok and none is active', async () => {
    stubRowFetch({ status: 'connected' })
    const user = userEvent.setup()
    renderDialog()
    await submitPrefilled(user)
    expect(
      await screen.findByRole('button', { name: 'Get a real certificate' }),
    ).toBeInTheDocument()
    const items = (await openRowMenu(user)).map((el) => el.textContent)
    expect(items).toEqual(['Show record', 'Diagnose'])
  })

  it('leads with a plain https link once the site is live', async () => {
    stubRowFetch({
      status: 'connected',
      proxy_certificate: { status: 'healthy', not_after: '2027-06-01' },
    })
    const user = userEvent.setup()
    renderDialog()
    await submitPrefilled(user)
    const link = await screen.findByRole('link', { name: 'Open live site' })
    expect(link).toHaveAttribute('href', 'https://web.apps.example.com')
    const items = (await openRowMenu(user)).map((el) => el.textContent)
    expect(items).toEqual(['Show record', 'Diagnose', 'Get a real certificate'])
  })

  it('shows no primary while the check has no status yet', async () => {
    stubRowFetch({})
    const user = userEvent.setup()
    renderDialog()
    await submitPrefilled(user)
    const items = (await openRowMenu(user)).map((el) => el.textContent)
    expect(items).toEqual(['Show record', 'Diagnose', 'Get a real certificate'])
  })
})
