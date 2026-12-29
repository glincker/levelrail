import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppAccessCard } from './AppAccessCard'
import accessEn from '../locales/en/appAccess.json'
import type { AppUrlAddress, AppUrls } from '../queries/appUrls'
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
  ns: ['appAccess'],
  defaultNS: 'appAccess',
  resources: { en: { appAccess: accessEn } },
  interpolation: { escapeValue: false },
})

const RAW = 'read tcp 127.0.0.1:1->127.0.0.1:2: connection reset by peer'
const hint = 'reachable' as const
const loop: AppUrlAddress = {
  kind: 'loopback',
  host: '127.0.0.1',
  url: 'http://127.0.0.1:2000',
  reachable_hint: hint,
}
const lan: AppUrlAddress = {
  kind: 'lan',
  host: '10.181.0.1',
  url: 'http://10.181.0.1:2000',
  reachable_hint: hint,
}
const pub: AppUrlAddress = {
  kind: 'public',
  host: '72.61.8.70',
  url: 'http://72.61.8.70:2000',
  reachable_hint: hint,
}
const auto: AppUrlAddress = {
  kind: 'domain',
  host: 'a.sslip.io',
  url: 'https://a.sslip.io',
  reachable_hint: 'unknown',
}
const custom: AppUrlAddress = {
  kind: 'domain',
  host: 'app.example.com',
  url: 'https://app.example.com',
  reachable_hint: 'unknown',
}

function mockApi(
  addresses: AppUrlAddress[],
  failing = false,
  extra: Partial<AppUrls> = {},
) {
  const urls: AppUrls = {
    app: 'a',
    container_port: 3000,
    host_port: 2000,
    bind_address: 'public',
    running: true,
    local_node: true,
    addresses,
    ...extra,
  }
  const targets = failing
    ? [
        {
          kind: 'container',
          url: 'http://127.0.0.1:2000/api/health',
          ok: false,
          failure: 'container_not_listening',
          detail: RAW,
        },
      ]
    : []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string) => {
      const body = input.endsWith('/check')
        ? { app: 'a', scope: 'x', targets }
        : input.endsWith('/static-sites')
          ? []
          : urls
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
}

function renderCard() {
  const qc = createTestQueryClient()
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={testI18n}>
        <AppAccessCard appName="a" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('AppAccessCard', () => {
  it('shows the custom domain as the hero and keeps advanced collapsed', async () => {
    mockApi([loop, lan, pub, auto, custom])
    renderCard()
    const hero = await screen.findByRole('region', { name: 'Open your app' })
    expect(hero.textContent).toContain('https://app.example.com')
    expect(
      screen
        .getByRole('button', { name: /Advanced/ })
        .getAttribute('aria-expanded'),
    ).toBe('false')
    expect(screen.queryByText('Container port')).toBeNull()
  })

  it('says the automatic address stays beside the custom domain', async () => {
    mockApi([loop, auto, custom])
    renderCard()
    expect(
      await screen.findByText(
        'The automatic address https://a.sslip.io stays on as a backup.',
      ),
    ).toBeTruthy()
  })

  it('falls back to the automatic domain, then the public ip', async () => {
    mockApi([loop, lan, pub, auto])
    const first = renderCard()
    expect(
      (await screen.findByRole('region', { name: 'Open your app' }))
        .textContent,
    ).toContain('https://a.sslip.io')
    first.unmount()
    mockApi([loop, lan, pub])
    renderCard()
    await waitFor(() =>
      expect(
        screen.getByRole('region', { name: 'Open your app' }).textContent,
      ).toContain('http://72.61.8.70:2000'),
    )
  })

  it('expands advanced and promotes the private address with no public address', async () => {
    mockApi([loop, lan])
    renderCard()
    const hero = await screen.findByRole('region', { name: 'Open your app' })
    expect(hero.textContent).toContain('http://10.181.0.1:2000')
    expect(
      screen
        .getByRole('button', { name: /Advanced/ })
        .getAttribute('aria-expanded'),
    ).toBe('true')
    expect(screen.getByText('Container port')).toBeTruthy()
  })

  it('shows how the hero was made and one next step', async () => {
    mockApi([loop, { ...auto, via: 'auto_dns' }], false, {
      next_action: 'set_apps_domain',
    })
    renderCard()
    const hero = await screen.findByRole('region', { name: 'Open your app' })
    expect(hero.textContent).toContain('Automatic DNS')
    expect(screen.getByRole('link', { name: 'Set apps domain' })).toBeTruthy()
  })

  it('offers the temporary address again when there is no main address', async () => {
    mockApi([])
    const respond = vi.mocked(fetch).getMockImplementation()!
    vi.mocked(fetch).mockImplementation((input, init) =>
      (input as string).endsWith('/auto-host')
        ? Promise.resolve(
            new Response(JSON.stringify({ enabled: false }), {
              status: 200,
              headers: { 'Content-Type': 'application/json' },
            }),
          )
        : respond(input, init),
    )
    renderCard()
    expect(await screen.findByRole('button', { name: 'Turn on' })).toBeTruthy()
  })

  it('hides the raw error until Show details', async () => {
    mockApi([loop, pub], true)
    renderCard()
    const toggle = await screen.findByRole('button', { name: 'Show details' })
    expect(
      screen.getByRole('region', { name: 'Open your app' }).textContent,
    ).toContain('Not answering')
    expect(screen.queryByText(RAW)).toBeNull()
    await userEvent.click(toggle)
    expect(screen.getByText(RAW)).toBeTruthy()
  })

  it('renders the static variant without container details', async () => {
    const json = (body: unknown) =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) => {
        if (input.endsWith('/static-sites')) {
          return json([{ name: 'a', domains: ['app.example.com'] }])
        }
        if (input.endsWith('/static-sites/a')) {
          return json({
            name: 'a',
            domains: ['app.example.com'],
            published: true,
            file_count: 1,
            size_bytes: 10,
            updated_at: '2026-01-02T03:04:05Z',
          })
        }
        if (input.endsWith('/certificates')) return json([])
        return json({
          app: 'a',
          container_port: 80,
          bind_address: 'public',
          running: false,
          local_node: true,
          addresses: [loop, pub, auto],
        })
      }),
    )
    renderCard()
    const hero = await screen.findByRole('region', { name: 'Live address' })
    expect(hero.textContent).toContain('https://a.sslip.io')
    expect(hero.textContent).toContain('Published')
    expect(screen.getByRole('link', { name: 'Open site' })).toBeTruthy()
    expect(screen.getByText('app.example.com')).toBeTruthy()
    expect(screen.queryByText('Not running')).toBeNull()
    expect(screen.queryByText('Container port')).toBeNull()
    expect(screen.queryByRole('button', { name: /Advanced/ })).toBeNull()
  })
})
