import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { maintenancePlan } from '../../lib/maintenancePresets'
import { browserTimeZone } from '../../lib/zonedTime'
import { ScheduleMaintenanceDialog } from './ScheduleMaintenanceDialog'

const NOW = new Date(2026, 11, 15, 14, 32)

function stubFetch() {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ id: 'm1' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function postedBody(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  const post = calls.find((c) => c[1]?.method === 'POST')
  return JSON.parse(post?.[1]?.body as string) as Record<string, unknown>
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
      expect(fetchMock).toHaveBeenCalled()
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
      expect(fetchMock).toHaveBeenCalled()
    })
    const plan = maintenancePlan('weekend', NOW.getTime(), browserTimeZone())
    const body = postedBody(fetchMock)
    expect(body.starts_at).toBe(new Date(plan.startMs).toISOString())
    expect(body.freeze).toBe(true)
  })

  it('shows the chosen preset prefilled under Customize', () => {
    openDialog()
    fireEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByLabelText(/Announce before start/)).toHaveValue('60')
    expect(screen.getByLabelText<HTMLInputElement>('Starts').value).toMatch(
      /^2026-12-\d\dT02:00$/,
    )
  })
})
