import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { CreateAlertRuleDialog } from './CreateAlertRuleDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function json(body: unknown, status = 200): Promise<Response> {
  return Promise.resolve({
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response)
}

describe('CreateAlertRuleDialog presets', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('High CPU preset submits the cpu threshold payload', async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const key = `${init?.method ?? 'GET'} ${urlOf(input)}`
      if (key === 'POST /api/v1/apps/demo-app/alerts')
        return json({ id: 'r' }, 201)
      if (key === 'GET /api/v1/notification-channels') return json([])
      if (key === 'GET /api/v1/apps/demo-app/jobs') return json([])
      return Promise.reject(new Error(`unexpected fetch: ${key}`))
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <CreateAlertRuleDialog appName="demo-app" />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Create rule' }))
    await screen.findByText('Create alert rule')
    const popup = document.querySelector(
      '[data-slot="dialog-content"]',
    ) as HTMLElement

    fireEvent.click(within(popup).getByRole('radio', { name: /High CPU/ }))
    expect(
      within(popup).getByRole('radio', { name: /High CPU/ }),
    ).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          (c) => urlOf(c[0]) === '/api/v1/apps/demo-app/alerts',
        ),
      ).toBe(true)
    })
    const call = fetchMock.mock.calls.find(
      (c) => urlOf(c[0]) === '/api/v1/apps/demo-app/alerts',
    )!
    const body = JSON.parse((call[1] as RequestInit).body as string) as Record<
      string,
      unknown
    >
    expect(body).toMatchObject({
      name: 'high-cpu',
      kind: 'threshold',
      metric: 'cpu_percent',
      comparator: '>',
      threshold: 80,
      for_duration: '5m',
    })
  })

  it('Database size preset fills the metric for the linked database', async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const key = `${init?.method ?? 'GET'} ${urlOf(input)}`
      if (key === 'POST /api/v1/apps/demo-app/alerts')
        return json({ id: 'r' }, 201)
      if (key === 'GET /api/v1/apps/demo-app')
        return json({
          name: 'demo-app',
          database_attachment: { database_name: 'maindb' },
        })
      if (key === 'GET /api/v1/notification-channels') return json([])
      if (key === 'GET /api/v1/apps/demo-app/jobs') return json([])
      return Promise.reject(new Error(`unexpected fetch: ${key}`))
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <CreateAlertRuleDialog appName="demo-app" />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Create rule' }))
    await screen.findByText('Create alert rule')
    const popup = document.querySelector(
      '[data-slot="dialog-content"]',
    ) as HTMLElement

    fireEvent.click(
      await within(popup).findByRole('radio', { name: /Database size/ }),
    )
    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          (c) => urlOf(c[0]) === '/api/v1/apps/demo-app/alerts',
        ),
      ).toBe(true)
    })
    const call = fetchMock.mock.calls.find(
      (c) => urlOf(c[0]) === '/api/v1/apps/demo-app/alerts',
    )!
    const body = JSON.parse((call[1] as RequestInit).body as string) as Record<
      string,
      unknown
    >
    expect(body).toMatchObject({
      name: 'db-size',
      kind: 'threshold',
      resource_id: 'database:maindb',
      metric: 'db_size_bytes.maindb',
    })
  })
})
