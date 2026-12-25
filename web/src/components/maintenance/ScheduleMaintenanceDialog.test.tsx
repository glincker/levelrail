import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { maintenancePlan } from '../../lib/maintenancePresets'
import { browserTimeZone } from '../../lib/zonedTime'
import { ScheduleMaintenanceDialog } from './ScheduleMaintenanceDialog'

const NOW = new Date(2026, 11, 15, 14, 32)

const CREATE_URL = '/api/v1/scheduled-maintenance'
const PLAN = {
  quiet: [{ group: 'down', kinds: ['app_unhealthy'] }],
  shared_firing: [],
  still_firing: [{ group: 'backup', kinds: ['backup_failed'] }],
  apps: ['web'],
  hidden_apps: 0,
  silence_allowed: true,
  scheduled: [],
  truncated: false,
}

function reply(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function stubFetch({
  plan = () => reply(PLAN),
  create = () => reply({ id: 'm1' }),
}: { plan?: () => Response; create?: () => Response } = {}) {
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(url === CREATE_URL ? create() : plan()),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function createCalls(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit?][]
  return calls.filter(
    ([url, init]) => url === CREATE_URL && init?.method === 'POST',
  )
}

function postedBody(fetchMock: ReturnType<typeof stubFetch>) {
  const init = createCalls(fetchMock)[0]?.[1]
  return JSON.parse(init?.body as string) as Record<string, unknown>
}

function openDialog() {
  renderWithQueryI18n(<ScheduleMaintenanceDialog />)
  fireEvent.click(screen.getByRole('button', { name: 'Schedule maintenance' }))
}

describe('maintenancePlan', () => {
  it('rolls tonight to the next 02:00 and weekend to Saturday', () => {
    const tonight = maintenancePlan('tonight', NOW.getTime(), 'UTC')
    expect(tonight.endMs - tonight.startMs).toBe(3_600_000)
    expect(tonight.startMs).toBeGreaterThan(NOW.getTime())
    const weekend = maintenancePlan('weekend', NOW.getTime(), 'UTC')
    expect(new Date(weekend.startMs).getUTCDay()).toBe(6)
    expect(weekend.freeze).toBe(true)
  })
})

describe('ScheduleMaintenanceDialog', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(NOW)
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('preselects tonight and submits it without opening Customize', async () => {
    const fetchMock = stubFetch()
    openDialog()
    expect(screen.getByRole('radio', { name: /Tonight/ })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() => {
      expect(createCalls(fetchMock)).toHaveLength(1)
    })
    const plan = maintenancePlan('tonight', NOW.getTime(), browserTimeZone())
    const body = postedBody(fetchMock)
    expect(body.title).toBe('Scheduled maintenance')
    expect(body.starts_at).toBe(new Date(plan.startMs).toISOString())
    expect(body.freeze).toBe(false)
  })

  it('submits the weekend plan with deploys held after choosing it', async () => {
    const fetchMock = stubFetch()
    openDialog()
    fireEvent.click(screen.getByRole('radio', { name: /This weekend/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() => {
      expect(createCalls(fetchMock)).toHaveLength(1)
    })
    const plan = maintenancePlan('weekend', NOW.getTime(), browserTimeZone())
    const body = postedBody(fetchMock)
    expect(body.starts_at).toBe(new Date(plan.startMs).toISOString())
    expect(body.freeze).toBe(true)
  })

  it('still schedules with quiet alerts when the plan cannot be loaded', async () => {
    const fetchMock = stubFetch({
      plan: () => reply({ error: 'boom' }, 500),
    })
    openDialog()
    expect(
      await screen.findByText(/preview could not be loaded/),
    ).toBeInTheDocument()
    fireEvent.click(
      screen.getByRole('switch', { name: 'Quiet alerts during the window' }),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Schedule' }))
    await waitFor(() => {
      expect(createCalls(fetchMock)).toHaveLength(1)
    })
    expect(postedBody(fetchMock).silence_alerts).toBe(true)
  })

  it('retries a failed submission with the same idempotency key', async () => {
    const fetchMock = stubFetch({
      create: () => reply({ error: 'timeout' }, 504),
    })
    openDialog()
    const submit = screen.getByRole('button', { name: 'Schedule' })
    fireEvent.click(submit)
    await screen.findByRole('alert')
    fireEvent.click(submit)
    await waitFor(() => {
      expect(createCalls(fetchMock)).toHaveLength(2)
    })
    const keys = createCalls(fetchMock).map(([, init]) =>
      new Headers(init?.headers).get('Idempotency-Key'),
    )
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
  })

  it('shows the chosen preset prefilled under Customize', () => {
    stubFetch()
    openDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByLabelText(/Announce before start/)).toHaveValue('60')
    expect(screen.getByLabelText<HTMLInputElement>('Starts').value).toMatch(
      /^2026-12-\d\dT02:00$/,
    )
  })
})
