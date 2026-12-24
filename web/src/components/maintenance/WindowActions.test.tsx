import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { ScheduledMaintenance } from '../../queries/scheduledMaintenance'
import { WindowActions } from './WindowActions'

const access = { allowed: true }
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => access.allowed }),
}))

const WINDOW: ScheduledMaintenance = {
  id: 'mw_1',
  title: 'Upgrade',
  message: '',
  scope: 'all',
  starts_at: '2030-01-01T02:00:00.000Z',
  ends_at: '2030-01-01T03:00:00.000Z',
  freeze: true,
  announce_lead_minutes: 0,
  state: 'active',
  created_at: '2029-12-31T00:00:00Z',
  silence_alerts: true,
}

const fetchMock = vi.fn<typeof fetch>(() =>
  Promise.resolve(
    new Response(JSON.stringify(WINDOW), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    }),
  ),
)

describe('WindowActions', () => {
  beforeEach(() => {
    access.allowed = true
    fetchMock.mockClear()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('extends to an absolute end and says deploys stay held', async () => {
    renderWithQueryI18n(<WindowActions window={WINDOW} />)
    fireEvent.click(screen.getByRole('button', { name: 'Extend' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByText(/deploys stay held/)).toBeInTheDocument()
    fireEvent.click(dialog.getByRole('radio', { name: /60 min/ }))
    fireEvent.click(dialog.getByRole('button', { name: 'Extend' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(1)
    })
    const [url, init] = fetchMock.mock.calls[0] ?? []
    expect(url).toBe('/api/v1/scheduled-maintenance/mw_1')
    expect(init?.method).toBe('PATCH')
    expect(JSON.parse(init?.body as string)).toEqual({
      ends_at: '2030-01-01T04:00:00.000Z',
      notify: false,
    })
  })

  it('ends only after a confirmation', async () => {
    renderWithQueryI18n(<WindowActions window={WINDOW} />)
    fireEvent.click(screen.getByRole('button', { name: 'End now' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(dialog.getByRole('button', { name: 'End now' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(1)
    })
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      '/api/v1/scheduled-maintenance/mw_1/end',
    )
  })

  it.each([
    ['without permission', WINDOW, false],
    ['for an ended window', { ...WINDOW, state: 'ended' as const }, true],
    [
      'for a domain window',
      { ...WINDOW, linked_domain: 'a.example.com' },
      true,
    ],
  ])('shows nothing %s', (_name, win, allowed) => {
    access.allowed = allowed
    renderWithQueryI18n(<WindowActions window={win} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
