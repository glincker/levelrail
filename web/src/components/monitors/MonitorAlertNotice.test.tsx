import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { Monitor } from '../../types/monitor'
import { MonitorAlertNotice } from './MonitorAlertNotice'

let granted = true
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => granted }),
}))

const monitors = [{ id: 'm1', name: 'Site' } as Monitor]

function stub(defaults: Response) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'POST') {
      return Promise.resolve(Response.json({ id: 'r1' }, { status: 201 }))
    }
    if (url.includes('alert-defaults')) return Promise.resolve(defaults.clone())
    if (url.includes('notification-channels')) {
      return Promise.resolve(
        Response.json([{ id: 'c1', name: 'Ops', enabled: true }]),
      )
    }
    if (url.includes('/apps'))
      return Promise.resolve(Response.json([{ name: 'web' }]))
    return Promise.resolve(Response.json({}))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const covered = (notified: boolean) =>
  Response.json([
    { kind: 'monitor_down', kind_enabled: false, kind_notified: notified },
  ])

afterEach(() => {
  granted = true
  vi.unstubAllGlobals()
})

describe('MonitorAlertNotice', () => {
  it('creates a monitor down rule on the picked channel', async () => {
    const fetchMock = stub(covered(false))
    renderWithQueryI18n(<MonitorAlertNotice monitors={monitors} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Alert me' }),
    )
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(post?.[0]).toBe('/api/v1/apps/web/alerts')
      expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
        kind: 'monitor_down',
        channel_id: 'c1',
      })
    })
  })

  it.each([
    ['a rule already notifies', covered(true)],
    ['rules fail to load', new Response('{}', { status: 500 })],
  ])('stays hidden when %s', async (_name, res) => {
    const fetchMock = stub(res)
    renderWithQueryI18n(<MonitorAlertNotice monitors={monitors} />)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByRole('button', { name: 'Alert me' })).toBeNull()
  })

  it('stays hidden without the ability', () => {
    granted = false
    const fetchMock = stub(covered(false))
    renderWithQueryI18n(<MonitorAlertNotice monitors={monitors} />)
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
