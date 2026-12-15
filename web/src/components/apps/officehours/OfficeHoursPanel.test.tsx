import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { OfficeHoursPanel } from './OfficeHoursPanel'

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('OfficeHoursPanel', () => {
  it('saves and clears a stop schedule', async () => {
    let stop = ''
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      const action = new URL(url, 'http://x').searchParams.get('action')
      if (init?.method === 'PUT') {
        const b = JSON.parse(init.body as string) as {
          schedule: string
          action: string
          timezone: string
        }
        if (b.action === 'stop') stop = b.schedule
        return Promise.resolve(json({}))
      }
      if (init?.method === 'DELETE') {
        stop = ''
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      const schedule =
        action === 'stop' && stop
          ? {
              app_name: 'web',
              action: 'stop',
              schedule: stop,
              timezone: 'UTC',
              next_run_at: '2026-12-14T18:00:00Z',
            }
          : undefined
      return Promise.resolve(json({ app: 'web', schedule, min_interval: '1m' }))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<OfficeHoursPanel appName="web" />)
    const input = await screen.findByLabelText('Schedule for Stop')
    const user = userEvent.setup()
    await user.type(input, '0 18 * * 1-5')
    await user.click(screen.getAllByRole('button', { name: 'Save' })[1]!)
    await waitFor(() => expect(stop).toBe('0 18 * * 1-5'))
    const clear = await screen.findAllByRole('button', { name: 'Clear' })
    await waitFor(() => expect(clear[1]).toBeEnabled())
    await user.click(clear[1]!)
    await waitFor(() => expect(stop).toBe(''))
  })

  it('shows an error state', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'x' }, 500))),
    )
    renderWithQueryI18n(<OfficeHoursPanel appName="web" />)
    expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
  })
})
