import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { matchOnCallPreset } from '../../lib/oncallPresets'
import { ScheduleDialog } from './ScheduleDialog'

afterEach(() => vi.unstubAllGlobals())

function stubFetch() {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ id: 'oc_1' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderDialog() {
  renderWithQueryI18n(
    <ScheduleDialog
      open
      onOpenChange={() => undefined}
      schedule={null}
      users={[]}
      nameOf={(id) => id}
    />,
  )
}

function postedBody(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  const post = calls.find((c) => c[1]?.method === 'POST')
  return JSON.parse(post?.[1]?.body as string) as Record<string, unknown>
}

describe('matchOnCallPreset', () => {
  it('ignores the weekday for daily hand-offs', () => {
    expect(matchOnCallPreset('daily', 3, '09:00')).toBe('daily')
    expect(matchOnCallPreset('weekly', 3, '09:00')).toBeNull()
  })
})

describe('ScheduleDialog', () => {
  it('preselects the weekly Monday rotation and saves it as is', async () => {
    const fetchMock = stubFetch()
    renderDialog()
    expect(screen.getByRole('radio', { name: /Weekly, Monday/ })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(postedBody(fetchMock)).toMatchObject({
      name: 'On-call',
      handoff: 'weekly',
      handoff_weekday: 1,
      handoff_time: '09:00',
    })
  })

  it('submits the daily rotation after choosing it', async () => {
    const fetchMock = stubFetch()
    renderDialog()
    fireEvent.click(screen.getByRole('radio', { name: /Daily/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(postedBody(fetchMock)).toMatchObject({ handoff: 'daily' })
  })

  it('defaults the start date to today in the browser zone', async () => {
    vi.stubEnv('TZ', 'America/New_York')
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-03-10T02:00:00Z'))
    const fetchMock = stubFetch()
    renderDialog()
    vi.useRealTimers()
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(postedBody(fetchMock)).toMatchObject({ start_date: '2026-03-09' })
    vi.unstubAllEnvs()
  })

  it('shows the preset values prefilled under Customize', () => {
    renderDialog()
    fireEvent.click(screen.getByRole('radio', { name: /Weekly, Friday/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByLabelText('Hand-off time')).toHaveValue('17:00')
    expect(screen.getByLabelText('Hand-off day')).toHaveValue('5')
  })
})
