import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainWafControl } from './DomainWafControl'
import type { Brand } from '../types/brand'
import { renderWithProviders } from '@/test/proxyTestUtils'

// Enforcement is covered by DomainMaintenanceControl.test.tsx; here the
// control's own states are under test, so the domain counts as enforced.
vi.mock('./domains/EnforcementGate', () => ({
  EnforcedBadge: ({ children }: { children: React.ReactNode }) => children,
  EnforcementNote: () => null,
}))

// DomainWafControl now renders a HelpLink, which reads brand.DocsURL via
// useBrand; mocked the same way CreateRegistryCredentialDialog.test.tsx
// mocks it for its own brand.DocsURL-dependent rendering.
vi.mock('../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: 'https://test.example/support',
    PrimaryColor: '#000000',
    LogoSVG: '',
    DocsURL: 'https://test.example/docs',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

function requestUrlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function fakeJsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderControl() {
  renderWithProviders(
    <DomainWafControl appName="demo-app" domain="app.example.com" />,
  )
}

describe('DomainWafControl', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('shows "Not protected" when nothing is configured', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(() =>
        Promise.resolve(
          fakeJsonResponse({
            domain: 'app.example.com',
            waf_enabled: false,
            waf_mode: 'detect',
            rate_limit_enabled: false,
            rate_limit_rps: 0,
            rate_limit_burst: 0,
          }),
        ),
      ),
    )

    renderControl()

    expect(await screen.findByText('Not protected')).toBeInTheDocument()
  })

  it('shows the enabled badge once the WAF is on', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(() =>
        Promise.resolve(
          fakeJsonResponse({
            domain: 'app.example.com',
            waf_enabled: true,
            waf_mode: 'block',
            rate_limit_enabled: false,
            rate_limit_rps: 0,
            rate_limit_burst: 0,
          }),
        ),
      ),
    )

    renderControl()

    expect(await screen.findByText('WAF/rate limit on')).toBeInTheDocument()
  })

  it('PUTs the enabled waf_enabled/waf_mode/rate limit fields on save', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >((input, init) => {
      const url = requestUrlOf(input)
      if (!url.endsWith('/waf')) {
        throw new Error(`unexpected fetch: ${url}`)
      }
      if (init?.method === 'PUT') {
        return Promise.resolve(
          fakeJsonResponse({
            domain: 'app.example.com',
            waf_enabled: true,
            waf_mode: 'detect',
            rate_limit_enabled: false,
            rate_limit_rps: 0,
            rate_limit_burst: 0,
          }),
        )
      }
      return Promise.resolve(
        fakeJsonResponse({
          domain: 'app.example.com',
          waf_enabled: false,
          waf_mode: 'detect',
          rate_limit_enabled: false,
          rate_limit_rps: 0,
          rate_limit_burst: 0,
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)

    renderControl()

    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /add waf/i }))
    await user.click(screen.getByRole('switch', { name: /owasp coraza waf/i }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const putCall = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(putCall).toBeDefined()
      const body = JSON.parse((putCall?.[1]?.body as string) ?? '{}') as {
        waf_enabled: boolean
        waf_mode: string
        rate_limit_rps: number
      }
      expect(body.waf_enabled).toBe(true)
      expect(body.waf_mode).toBe('detect')
      expect(body.rate_limit_rps).toBe(0)
    })
  })
})

describe('turning off', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('asks first and sends nothing until confirmed', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve(
        fakeJsonResponse({
          domain: 'app.example.com',
          waf_enabled: true,
          waf_mode: 'block',
          rate_limit_enabled: false,
          rate_limit_rps: 0,
          rate_limit_burst: 0,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderControl()
    const removed = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Turn off' }))
    const dialog = screen.getByRole('dialog')
    expect(removed()).toHaveLength(0)
    await user.click(within(dialog).getByRole('button', { name: 'Turn off' }))
    await waitFor(() => expect(removed()).toHaveLength(1))
  })
})

describe('failed load', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers a retry and never reports the setting as off', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    renderControl()
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
    expect(screen.queryByText('Not protected')).not.toBeInTheDocument()
  })
})
