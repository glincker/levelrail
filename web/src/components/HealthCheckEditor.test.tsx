import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { HealthCheckEditor } from './HealthCheckEditor'
import i18n from '../i18n'
import type { AppDetail } from '../types/appDetail'
import type { Brand } from '../types/brand'
import { createTestQueryClient } from '@/test/testQueryClient'
import { toast } from '@/components/ui/toast'

// Lazy namespaces: load before render so the card does not suspend.
await i18n.loadNamespaces([
  'common',
  'appPages',
  'appRows',
  'deploys',
  'resources',
])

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

function fakeApp(overrides: Partial<AppDetail> = {}): AppDetail {
  return {
    name: 'demo-app',
    image: 'demo-app:latest',
    port: 3000,
    strategy: 'rolling',
    replicas: 1,
    bind_address: 'private',
    suspended: false,
    env_dirty: false,
    ...overrides,
  }
}

const PRESET_CATALOG = {
  presets: [
    { id: 'healthz', path: '/healthz', hint: '' },
    { id: 'health', path: '/health', hint: '' },
    { id: 'api-health', path: '/api/health', hint: '' },
    { id: 'ping', path: '/ping', hint: '' },
    { id: 'status', path: '/status', hint: '' },
    { id: 'up', path: '/up', hint: 'Rails' },
  ],
  readiness: { interval_seconds: 5, timeout_seconds: 2, failures: 0 },
  liveness: { interval_seconds: 30, timeout_seconds: 0, failures: 3 },
}

function renderEditor(app: AppDetail, discovery: unknown = {}) {
  const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve({
      ok: true,
      status: 200,
      json: () =>
        Promise.resolve(
          init?.method === 'POST'
            ? discovery
            : init?.body === undefined
              ? PRESET_CATALOG
              : JSON.parse((init?.body as string | undefined) ?? '{}'),
        ),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <HealthCheckEditor app={app} />
    </QueryClientProvider>,
  )
  return fetchMock
}

function sentBody(fetchMock: ReturnType<typeof vi.fn>): AppDetail {
  const put = fetchMock.mock.calls.find(
    (call) => (call[1] as RequestInit | undefined)?.method === 'PUT',
  )
  expect(put).toBeDefined()
  return JSON.parse((put?.[1] as RequestInit).body as string) as AppDetail
}

describe('HealthCheckEditor', () => {
  it('saves an HTTPS readiness probe with redirect and status settings', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Readiness probe' }))
    await user.click(screen.getByRole('button', { name: 'Custom path' }))
    await user.type(
      screen.getByLabelText('Path', { selector: '#readiness-path' }),
      '/health',
    )
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    await user.click(screen.getByRole('switch', { name: 'HTTPS' }))
    await user.click(
      screen.getByRole('switch', { name: /Skip TLS verification/ }),
    )
    await user.click(screen.getByRole('switch', { name: /Follow redirects/ }))
    await user.type(
      screen.getByLabelText('Expected status', {
        selector: '#readiness-expected-status',
      }),
      '200-399',
    )
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      expect(sentBody(fetchMock).health?.readiness).toEqual({
        path: '/health',
        scheme: 'https',
        tls_skip_verify: true,
        follow_redirects: false,
        expected_status: '200-399',
        // Custom-path mode prefills the readiness timing defaults since
        // the field started blank (see healthCheckDefaults.ts).
        interval: 5_000_000_000,
        timeout: 2_000_000_000,
      })
    })
  })

  it('refuses a credential header, then saves a plain one', async () => {
    const fetchMock = renderEditor(
      fakeApp({ health: { readiness: { path: '/up' } } }),
    )
    const user = userEvent.setup()

    await user.click(
      screen.getAllByRole('button', { name: /^Advanced/ })[0] as HTMLElement,
    )
    await user.click(screen.getByRole('button', { name: 'Add header' }))
    const name = screen.getByRole('textbox', { name: 'Header name' })
    await user.type(name, 'Authorization')
    await user.type(
      screen.getByRole('textbox', { name: 'Header value' }),
      'https',
    )
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))
    expect(
      await screen.findByText(/This header is not allowed/),
    ).toBeInTheDocument()

    await user.clear(name)
    await user.type(name, 'X-Forwarded-Proto')
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))
    await waitFor(() => {
      expect(sentBody(fetchMock).health?.readiness?.headers).toEqual({
        'X-Forwarded-Proto': 'https',
      })
    })
  })

  it('says a saved health check needs no restart', async () => {
    const add = vi.spyOn(toast, 'add')
    renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      expect(add).toHaveBeenCalledWith(
        expect.objectContaining({
          type: 'success',
          description:
            'No restart needed, the new checks apply to the running app.',
        }),
      )
    })
    add.mockRestore()
  })

  it('saves an exec liveness probe as a shell command', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Liveness probe' }))
    await user.click(
      screen.getByRole('switch', { name: /Run a command instead of HTTP/ }),
    )
    await user.type(screen.getByLabelText('Command'), 'redis-cli ping')
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      expect(sentBody(fetchMock).health?.liveness).toEqual({
        path: '',
        exec: ['/bin/sh', '-c', 'redis-cli ping'],
      })
    })
  })

  it('rejects a malformed expected status without saving', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Readiness probe' }))
    await user.click(screen.getByRole('button', { name: 'Custom path' }))
    await user.type(
      screen.getByLabelText('Path', { selector: '#readiness-path' }),
      '/',
    )
    await user.click(screen.getByRole('button', { name: /^Advanced/ }))
    await user.type(
      screen.getByLabelText('Expected status', {
        selector: '#readiness-expected-status',
      }),
      '399-200',
    )
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    expect(await screen.findByText(/runs backwards/)).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'PUT'),
    ).toBe(false)
  })

  it('round-trips an existing exec probe and keeps ready_timeout', async () => {
    const app = fakeApp({
      health: {
        liveness: {
          path: '',
          exec: ['/bin/sh', '-c', 'pg_isready -U app'],
          failures: 3,
        },
        ready_timeout: 90_000_000_000,
      },
    })
    const fetchMock = renderEditor(app)
    const user = userEvent.setup()

    expect(
      screen.getByText(/Currently: exec pg_isready -U app/),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Command')).toHaveValue('pg_isready -U app')
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      const body = sentBody(fetchMock)
      expect(body.health?.liveness).toEqual({
        path: '',
        exec: ['/bin/sh', '-c', 'pg_isready -U app'],
        failures: 3,
      })
      expect(body.health?.ready_timeout).toBe(90_000_000_000)
    })
  })

  it('a one-click preset fills path, interval, timeout and failures', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Readiness probe' }))
    await user.click(await screen.findByRole('button', { name: '/healthz' }))
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      expect(sentBody(fetchMock).health?.readiness).toEqual({
        path: '/healthz',
        follow_redirects: true,
        interval: 5_000_000_000,
        timeout: 2_000_000_000,
      })
    })
  })

  it('"No health check" in the preset picker disables the probe', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Readiness probe' }))
    await user.click(await screen.findByRole('button', { name: '/healthz' }))
    await user.click(screen.getByRole('button', { name: 'No health check' }))
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      expect(sentBody(fetchMock).health?.readiness).toBeNull()
    })
  })

  it('"Same as readiness" copies the readiness probe onto liveness', async () => {
    const fetchMock = renderEditor(fakeApp())
    const user = userEvent.setup()

    const copyButton = screen.getByRole('button', { name: 'Same as readiness' })
    expect(copyButton).toBeDisabled()

    await user.click(screen.getByRole('switch', { name: 'Readiness probe' }))
    await user.click(await screen.findByRole('button', { name: '/api/health' }))
    expect(copyButton).toBeEnabled()
    await user.click(copyButton)
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))

    await waitFor(() => {
      const body = sentBody(fetchMock)
      expect(body.health?.readiness?.path).toBe('/api/health')
      expect(body.health?.liveness).toMatchObject({
        path: '/api/health',
        follow_redirects: true,
      })
      // liveness keeps its own timing defaults, not readiness's.
      expect(body.health?.liveness?.interval).toBe(30_000_000_000)
      expect(body.health?.liveness?.failures).toBe(3)
    })
  })

  it('detects a path and fills both probes, saving only on submit', async () => {
    const fetchMock = renderEditor(fakeApp(), {
      name: 'demo-app',
      found: '/health',
      attempts: [{ path: '/health', success: true, latency_ms: 4 }],
    })
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: /Detect a web path/ }))
    expect(await screen.findByText(/Ready check: \/health/)).toBeVisible()
    expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'PUT')).toBe(
      false,
    )
    await user.click(screen.getByRole('button', { name: 'Save health checks' }))
    await waitFor(() => {
      const { health } = sentBody(fetchMock)
      expect(health?.readiness?.path).toBe('/health')
      expect(health?.liveness?.path).toBe('/health')
    })
  })

  it('leaves the probes alone and explains when no path answers', async () => {
    renderEditor(fakeApp(), {
      name: 'demo-app',
      attempts: [{ path: '/', success: false, error: '404', latency_ms: 4 }],
    })
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: /Detect a web path/ }))
    expect(await screen.findByText(/No usual path answered/)).toBeVisible()
    expect(
      screen.getByRole('switch', { name: 'Readiness probe' }),
    ).not.toBeChecked()
  })
})
