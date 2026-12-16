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

// Same "METHOD url -> handler table" shape RegistryImagePicker.test.tsx's
// own mockFetchRoutes establishes.
function mockFetchRoutes(
  routes: Record<string, () => Promise<Response>>,
): ReturnType<typeof vi.fn> {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrlOf(input)
    const method = init?.method ?? 'GET'
    const handler = routes[`${method} ${url}`]
    if (handler) return handler()
    return Promise.reject(new Error(`unexpected fetch: ${method} ${url}`))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function jsonRoute(body: unknown, status = 200): () => Promise<Response> {
  return () => Promise.resolve(fakeJsonResponse(body, status))
}

// Mirrors RegistryImagePicker.test.tsx's own pickOption (retrying the
// open+click pair on base-ui's Select) plus a leading pointerDown:
// SelectItem only commits a plain click as a real selection once a
// pointerdown on that same item preceded it, which a real click always
// does but fireEvent.click alone does not synthesize.
async function pickOption(
  container: HTMLElement,
  triggerId: string,
  optionText: string,
) {
  const trigger = container.querySelector(`#${triggerId}`)
  if (!trigger) throw new Error(`no trigger with id ${triggerId}`)
  const maxAttempts = 5
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    fireEvent.click(trigger)
    try {
      const option = screen.getByText(optionText)
      fireEvent.pointerDown(option, { pointerType: 'mouse' })
      fireEvent.click(option)
      return
    } catch (err) {
      if (attempt === maxAttempts) throw err
      await new Promise((resolve) => setTimeout(resolve, 20))
    }
  }
}

function renderDialog() {
  const queryClient = createTestQueryClient()
  return render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <CreateAlertRuleDialog appName="demo-app" />
      </QueryClientProvider>
    </AllI18n>,
  )
}

// The dialog popup renders through a portal, outside RTL's own
// `container` root, so every subsequent lookup below is scoped to the
// popup element this returns (or to `screen`/`document`), never to
// `container`.
async function openPopup() {
  fireEvent.click(screen.getByRole('button', { name: 'Create rule' }))
  await screen.findByText('Create alert rule')
  const popup = document.querySelector('[data-slot="dialog-content"]')
  if (!popup) throw new Error('dialog content did not render')
  return popup as HTMLElement
}

// The dialog opens on the Crash loop preset; most cases below exercise the
// full form, so they switch to Custom, which restores the threshold defaults.
async function openDialog() {
  const popup = await openPopup()
  fireEvent.click(within(popup).getByRole('radio', { name: /Custom/ }))
  return popup
}

describe('CreateAlertRuleDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('opens on the Crash loop preset and submits it as is', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
      'POST /api/v1/apps/demo-app/alerts': jsonRoute({ id: 'r0' }, 201),
    })
    renderDialog()
    const popup = await openPopup()

    expect(
      within(popup).getByRole('radio', { name: /Crash loop/ }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(within(popup).getByLabelText('Name')).toHaveValue('crashloop')
    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      const post = fetchMock.mock.calls.find(
        ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
      )
      expect(post).toBeDefined()
      const body: unknown = JSON.parse((post![1] as RequestInit).body as string)
      expect(body).toMatchObject({
        name: 'crashloop',
        kind: 'crashloop',
        restart_count_threshold: 3,
      })
    })
  })

  it('Custom restores the threshold defaults and clears the preset name', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
    })
    renderDialog()
    const popup = await openDialog()

    expect(
      within(popup).getByRole('radio', { name: /Custom/ }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(within(popup).getByLabelText('Name')).toHaveValue('')
    expect(popup.querySelector('#rule-metric')).toBeInTheDocument()
  })

  it('renders the metric field as a closed enum select, not free text', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
    })
    renderDialog()
    const popup = await openDialog()

    expect(popup.querySelector('input#rule-metric')).not.toBeInTheDocument()
    const trigger = popup.querySelector('#rule-metric')
    expect(trigger).toBeInTheDocument()
    expect(trigger?.tagName).toBe('BUTTON')

    fireEvent.click(trigger!)
    expect(await screen.findByText('CPU usage (%)')).toBeInTheDocument()
    expect(screen.getByText('Memory usage')).toBeInTheDocument()
    expect(screen.getByText('Disk write')).toBeInTheDocument()
  })

  it('warns that a rule with no notify channel notifies nobody', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
    })
    renderDialog()
    const popup = await openDialog()

    expect(within(popup).getByRole('status')).toBeInTheDocument()
  })

  it('renders the for-duration field as a number+unit DurationInput defaulting to 2 minutes', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
    })
    renderDialog()
    const popup = await openDialog()

    expect(popup.querySelector('input#rule-for-duration')).toBeInTheDocument()
    expect(
      (popup.querySelector('input#rule-for-duration') as HTMLInputElement)
        .value,
    ).toBe('2')
    expect(screen.getByText('Minutes')).toBeInTheDocument()
  })

  it('submits the chosen metric and a composed for_duration string', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
      'POST /api/v1/apps/demo-app/alerts': jsonRoute(
        {
          id: 'rule_1',
          name: 'high-mem',
          kind: 'threshold',
          resource_id: 'app:demo-app',
          metric: 'memory_usage_bytes',
          comparator: '>',
          threshold: 80,
          for_duration: '10m',
          restart_count_threshold: 0,
          enabled: true,
        },
        201,
      ),
    })
    renderDialog()
    const popup = await openDialog()

    fireEvent.change(within(popup).getByLabelText('Name'), {
      target: { value: 'high-mem' },
    })
    await pickOption(popup, 'rule-metric', 'Memory usage')

    const durationAmount = popup.querySelector(
      'input#rule-for-duration',
    ) as HTMLInputElement
    fireEvent.change(durationAmount, { target: { value: '10' } })

    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        (c) =>
          requestUrlOf(c[0] as RequestInfo | URL) ===
          '/api/v1/apps/demo-app/alerts',
      )
      expect(call).toBeDefined()
    })

    const call = fetchMock.mock.calls.find(
      (c) =>
        requestUrlOf(c[0] as RequestInfo | URL) ===
        '/api/v1/apps/demo-app/alerts',
    )!
    const body = JSON.parse((call[1] as RequestInit).body as string) as {
      metric?: string
      for_duration?: string
    }
    expect(body.metric).toBe('memory_usage_bytes')
    expect(body.for_duration).toBe('10m')
  })

  it('creates a control_plane_backup_stale rule with no kind-specific required fields', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
      'POST /api/v1/apps/demo-app/alerts': jsonRoute(
        {
          id: 'rule_2',
          name: 'cp-backup',
          kind: 'control_plane_backup_stale',
          resource_id: 'app:demo-app',
          restart_count_threshold: 0,
          enabled: true,
        },
        201,
      ),
    })
    renderDialog()
    const popup = await openDialog()

    fireEvent.change(within(popup).getByLabelText('Name'), {
      target: { value: 'cp-backup' },
    })
    await pickOption(popup, 'rule-kind', 'Control plane backup stale')
    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        (c) =>
          requestUrlOf(c[0] as RequestInfo | URL) ===
          '/api/v1/apps/demo-app/alerts',
      )
      expect(call).toBeDefined()
      const body = JSON.parse((call![1] as RequestInit).body as string) as {
        kind: string
        for_duration?: string
      }
      expect(body.kind).toBe('control_plane_backup_stale')
      expect(body.for_duration).toBe('72h')
    })
  })
  it('offers deploy_failed with no threshold fields and hides monitor_down when monitors are off', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
      'GET /api/v1/monitors': () =>
        Promise.resolve(fakeJsonResponse(null, 404)),
    })
    renderDialog()
    const popup = await openDialog()

    await pickOption(popup, 'rule-kind', 'Deploy failed')
    expect(within(popup).getByText(/What to do/)).toBeInTheDocument()
    expect(popup.querySelector('input#rule-for-duration')).toBeNull()

    fireEvent.click(popup.querySelector('#rule-kind') as HTMLElement)
    expect(screen.queryByText('Monitor down')).toBeNull()
  })

  it('prefills the traffic drop fields and scopes to one domain', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
      'GET /api/v1/domains': jsonRoute([
        { domain: 'shop.example.com', service_name: 'demo-app' },
        { domain: 'other.example.com', service_name: 'other' },
      ]),
      'POST /api/v1/apps/demo-app/alerts': jsonRoute({ id: 'r1' }, 201),
    })
    renderDialog()
    const popup = await openDialog()

    fireEvent.change(popup.querySelector('#rule-name')!, {
      target: { value: 'drop' },
    })
    await pickOption(popup, 'rule-kind', 'Domain traffic drop')

    expect(
      await within(popup).findByLabelText('Drop below percent of yesterday'),
    ).toHaveValue(50)
    expect(
      within(popup).getByLabelText('Minimum requests yesterday'),
    ).toHaveValue(20)
    expect(within(popup).getByLabelText('Window')).toBeInTheDocument()

    await pickOption(popup, 'rule-traffic-domain', 'shop.example.com')
    expect(screen.queryByText('other.example.com')).not.toBeInTheDocument()
    fireEvent.click(within(popup).getByRole('button', { name: 'Create rule' }))

    await waitFor(() => {
      const post = fetchMock.mock.calls.find(
        ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
      )
      expect(post).toBeDefined()
      const body: unknown = JSON.parse((post![1] as RequestInit).body as string)
      expect(body).toMatchObject({
        kind: 'domain_traffic_drop',
        resource_id: 'domain:shop.example.com',
        for_duration: '1h',
        threshold: 50,
        restart_count_threshold: 20,
      })
    })
  })

  it('shows only days left for the parked certificate kind', async () => {
    mockFetchRoutes({
      'GET /api/v1/notification-channels': jsonRoute([]),
      'GET /api/v1/apps/demo-app/jobs': jsonRoute([]),
    })
    renderDialog()
    const popup = await openDialog()

    await pickOption(popup, 'rule-kind', 'Parked domain certificate expiry')
    expect(await within(popup).findByLabelText('Days left')).toHaveValue(14)
    expect(within(popup).queryByLabelText('Window')).not.toBeInTheDocument()
  })
})
