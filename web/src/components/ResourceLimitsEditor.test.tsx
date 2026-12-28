import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { ResourceLimitsEditor } from './ResourceLimitsEditor'
import type { AppDetail } from '../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../test/allI18n'

const guard = vi.hoisted(() => vi.fn<(dirty: boolean) => null>(() => null))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: guard }))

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

function wasCalledWith(
  fetchMock: ReturnType<typeof vi.fn>,
  url: string,
  method: string,
): boolean {
  return fetchMock.mock.calls.some(
    (call) =>
      requestUrlOf(call[0] as RequestInfo | URL) === url &&
      ((call[1] as RequestInit | undefined)?.method ?? 'GET') === method,
  )
}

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

function renderEditor(app: AppDetail, fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock)
  const queryClient = createTestQueryClient()
  return render(
    <QueryClientProvider client={queryClient}>
      <AllI18n>
        <ResourceLimitsEditor app={app} />
      </AllI18n>
    </QueryClientProvider>,
  )
}

function nodeAwareFetchMock(putResult: AppDetail) {
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrlOf(input)
    const method = init?.method ?? 'GET'
    if (url === '/api/v1/nodes/node-1') {
      return Promise.resolve(
        fakeJsonResponse({
          id: 'node-1',
          name: 'node-alpha',
          status: 'online',
          schedulable: true,
          accepts_app_workloads: true,
          accepts_build_workloads: true,
          created_at: '2026-01-01T00:00:00Z',
        }),
      )
    }
    if (url.startsWith('/api/v1/nodes/node-1/metrics')) {
      const isMemory = url.includes('metric=memory_usage_bytes')
      return Promise.resolve(
        fakeJsonResponse({
          metric: isMemory ? 'memory_usage_bytes' : 'cpu_percent',
          points: [
            {
              timestamp: '2026-01-01T00:00:00Z',
              value: isMemory ? 268_435_456 : 12.5,
              count: 1,
            },
          ],
          resource_count: 2,
        }),
      )
    }
    if (url === '/api/v1/apps/demo-app' && method === 'PUT') {
      return Promise.resolve(fakeJsonResponse(putResult, 200))
    }
    return Promise.reject(new Error(`unexpected fetch: ${url} ${method}`))
  })
}

describe('ResourceLimitsEditor', () => {
  it('shows a node capacity hint next to the memory and CPU fields once enabled', async () => {
    const app = fakeApp({ node_id: 'node-1' })
    renderEditor(app, nodeAwareFetchMock(app))
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Memory limit' }))
    await waitFor(() => {
      expect(screen.getByText(/node-alpha/)).toBeInTheDocument()
    })
    expect(screen.getByText(/256.*MiB memory in use/)).toBeInTheDocument()

    await user.click(screen.getByRole('switch', { name: 'CPU limit' }))
    await waitFor(() => {
      expect(screen.getByText(/12\.5% CPU in use/)).toBeInTheDocument()
    })
  })

  it('does not show a hint or block the form when the app has no node assigned', async () => {
    const app = fakeApp()
    const fetchMock = nodeAwareFetchMock(app)
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Memory limit' }))
    expect(screen.queryByText(/currently has/)).not.toBeInTheDocument()

    await user.clear(screen.getByLabelText('Limit (MiB)'))
    await user.type(screen.getByLabelText('Limit (MiB)'), '512')
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )

    await waitFor(() => {
      expect(wasCalledWith(fetchMock, '/api/v1/apps/demo-app', 'PUT')).toBe(
        true,
      )
    })
  })

  it('still submits successfully when the node capacity hint fails to load', async () => {
    const app = fakeApp({ node_id: 'node-1' })
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = requestUrlOf(input)
      const method = init?.method ?? 'GET'
      if (url === '/api/v1/nodes/node-1') {
        return Promise.resolve(fakeJsonResponse({ error: 'not found' }, 404))
      }
      if (url.startsWith('/api/v1/nodes/node-1/metrics')) {
        return Promise.resolve(fakeJsonResponse({ error: 'not found' }, 404))
      }
      if (url === '/api/v1/apps/demo-app' && method === 'PUT') {
        return Promise.resolve(fakeJsonResponse(app, 200))
      }
      return Promise.reject(new Error(`unexpected fetch: ${url} ${method}`))
    })
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'CPU limit' }))
    await user.clear(screen.getByLabelText('Limit (cores)'))
    await user.type(screen.getByLabelText('Limit (cores)'), '0.5')
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )

    await waitFor(() => {
      expect(wasCalledWith(fetchMock, '/api/v1/apps/demo-app', 'PUT')).toBe(
        true,
      )
    })
    expect(screen.queryByText(/currently has/)).not.toBeInTheDocument()
  })

  it('guards a changed field and releases it after save', async () => {
    const app = fakeApp()
    renderEditor(app, nodeAwareFetchMock(app))
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'CPU limit' }))
    expect(guard).toHaveBeenLastCalledWith(true)
    await user.clear(screen.getByLabelText('Limit (cores)'))
    await user.type(screen.getByLabelText('Limit (cores)'), '1')
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )
    await waitFor(() => {
      expect(guard).toHaveBeenLastCalledWith(false)
    })
  })

  it('keeps the resource fields it does not edit', async () => {
    const app = fakeApp({
      resources: {
        shm_size_bytes: 1024,
        gpu: { count: 1 },
      } as AppDetail['resources'],
    })
    const fetchMock = nodeAwareFetchMock(app)
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'CPU limit' }))
    await user.clear(screen.getByLabelText('Limit (cores)'))
    await user.type(screen.getByLabelText('Limit (cores)'), '1')
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )
    await waitFor(() => {
      expect(wasCalledWith(fetchMock, '/api/v1/apps/demo-app', 'PUT')).toBe(
        true,
      )
    })
    const init = fetchMock.mock.calls.find(
      (call) => call[1]?.method === 'PUT',
    )?.[1]
    const sent = JSON.parse(init?.body as string) as {
      resources: Record<string, unknown>
    }
    expect(sent.resources).toMatchObject({
      shm_size_bytes: 1024,
      gpu: { count: 1 },
      nano_cpus: 1_000_000_000,
    })
  })

  it('links a validation message to its field', async () => {
    const app = fakeApp()
    renderEditor(app, nodeAwareFetchMock(app))
    const user = userEvent.setup()

    await user.click(screen.getByRole('switch', { name: 'Memory limit' }))
    await user.clear(screen.getByLabelText('Limit (MiB)'))
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )

    const input = screen.getByLabelText('Limit (MiB)')
    await waitFor(() => {
      expect(input).toHaveAttribute('aria-invalid', 'true')
    })
    expect(input).toHaveAccessibleDescription(/positive whole number/)
  })

  it('fills both limits from a size card and says what will be saved', async () => {
    const app = fakeApp()
    const fetchMock = nodeAwareFetchMock(app)
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    expect(screen.getByRole('radio', { name: /No limit/ })).toBeChecked()
    await user.click(screen.getByRole('radio', { name: /Medium/ }))
    expect(screen.getByLabelText('Limit (MiB)')).toHaveValue('512')
    expect(screen.getByText(/up to 512 MB of memory and 0.5 CPU/)).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )
    await waitFor(() => {
      const put = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')
      const body = JSON.parse(put?.[1]?.body as string) as AppDetail
      expect(body.resources).toMatchObject({
        memory_bytes: 536_870_912,
        nano_cpus: 500_000_000,
      })
    })
  })

  it('refuses values Docker would reject at deploy', async () => {
    const app = fakeApp()
    const fetchMock = nodeAwareFetchMock(app)
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    await user.click(screen.getByRole('radio', { name: /Medium/ }))
    await user.clear(screen.getByLabelText('Limit (MiB)'))
    await user.type(screen.getByLabelText('Limit (MiB)'), '5')
    await user.clear(screen.getByLabelText('Limit (cores)'))
    await user.type(screen.getByLabelText('Limit (cores)'), '0.001')
    await user.click(screen.getByRole('button', { name: /swap and cpu/i }))
    await user.click(screen.getByRole('switch', { name: 'CPU pinning' }))
    const cpus = screen.getByPlaceholderText('0-3')
    await user.clear(cpus)
    await user.type(cpus, '3-1')
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )

    expect(await screen.findByText(/at least 6 MiB/)).toBeVisible()
    expect(screen.getByText(/at least 0.01 cores/)).toBeVisible()
    expect(screen.getByText(/low to high/)).toBeVisible()
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'PUT')).toBe(false)
  })

  it('warns, without blocking, when the limit is below current usage', async () => {
    const app = fakeApp()
    const base = nodeAwareFetchMock(app)
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
      requestUrlOf(input).startsWith('/api/v1/apps-metrics')
        ? Promise.resolve(
            fakeJsonResponse([
              { name: 'demo-app', memory_usage_bytes: 734_003_200 },
            ]),
          )
        : base(input, init),
    )
    renderEditor(app, fetchMock)
    const user = userEvent.setup()

    await user.click(screen.getByRole('radio', { name: /Medium/ }))
    expect(await screen.findByText(/uses about 700/)).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: /save resource limits/i }),
    )
    await waitFor(() => {
      expect(wasCalledWith(fetchMock, '/api/v1/apps/demo-app', 'PUT')).toBe(
        true,
      )
    })
  })

  it('turns swap off together with the limits, since it needs one', async () => {
    const app = fakeApp({
      resources: {
        memory_bytes: 536_870_912,
        nano_cpus: 0,
        swap_memory_bytes: 1_073_741_824,
      },
    })
    renderEditor(app, nodeAwareFetchMock(app))
    const user = userEvent.setup()

    expect(screen.getByRole('switch', { name: 'Swap limit' })).toBeChecked()
    await user.click(screen.getByRole('radio', { name: /No limit/ }))
    expect(screen.getByRole('switch', { name: 'Swap limit' })).not.toBeChecked()
  })

  it.each([
    ['On', undefined, true],
    ['Off', true, false],
    ['Server default', true, undefined],
  ])(
    'saves the read-only root choice %s and keeps the other fields',
    async (label, stored, sentValue) => {
      const app = fakeApp({
        resources: {
          memory_bytes: 536_870_912,
          cpuset_cpus: '0-1',
          read_only_rootfs: stored,
        },
      })
      const fetchMock = nodeAwareFetchMock(app)
      renderEditor(app, fetchMock)
      const user = userEvent.setup()

      await user.click(screen.getByRole('combobox', { name: 'Read-only root' }))
      await user.click(await screen.findByRole('option', { name: label }))
      await user.click(
        screen.getByRole('button', { name: /save resource limits/i }),
      )
      await waitFor(() => {
        expect(wasCalledWith(fetchMock, '/api/v1/apps/demo-app', 'PUT')).toBe(
          true,
        )
      })
      const put = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')
      const body = JSON.parse(put?.[1]?.body as string) as AppDetail
      expect(body.resources?.read_only_rootfs).toBe(sentValue)
      expect(body.resources).toMatchObject({
        memory_bytes: 536_870_912,
        cpuset_cpus: '0-1',
      })
    },
  )
})
