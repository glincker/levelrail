import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { Monitor } from '../../types/monitor'
import { ProtectedMonitorFix } from './ProtectedMonitorFix'

const monitor = {
  id: 'm1',
  name: 'Site',
  kind: 'http',
  enabled: true,
  url: 'https://a.example.com',
  state: 'down',
} as Monitor

function stub(code: number) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'PATCH'
        ? Response.json(monitor)
        : Response.json({
            monitor_id: 'm1',
            raw: [{ at: 1, ok: false, latency_ms: 3, code }],
            rollup: [],
          }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function patchBody(fetchMock: ReturnType<typeof stub>): unknown {
  const call = fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')
  return JSON.parse(call?.[1]?.body as string)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ProtectedMonitorFix', () => {
  it('offers nothing for another failure', async () => {
    const fetchMock = stub(503)
    const { container } = renderWithQueryI18n(
      <ProtectedMonitorFix monitor={monitor} />,
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container).toBeEmptyDOMElement()
  })

  it('counts 401 as up and keeps the default range', async () => {
    const fetchMock = stub(401)
    renderWithQueryI18n(<ProtectedMonitorFix monitor={monitor} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Count 401 as up' }),
    )
    await waitFor(() => {
      expect(patchBody(fetchMock)).toEqual({
        expect: [
          { min: 200, max: 399 },
          { min: 401, max: 401 },
        ],
      })
    })
  })

  it('sends the password as a header and clears it', async () => {
    const fetchMock = stub(401)
    renderWithQueryI18n(<ProtectedMonitorFix monitor={monitor} />)
    await userEvent.click(
      await screen.findByRole('button', {
        name: 'Add the password to the check',
      }),
    )
    await userEvent.type(screen.getByLabelText('Username'), 'ann')
    await userEvent.type(screen.getByLabelText('Password'), 'pw')
    await userEvent.click(screen.getByRole('button', { name: 'Save to check' }))
    await waitFor(() => {
      expect(patchBody(fetchMock)).toEqual({
        headers: { Authorization: `Basic ${btoa('ann:pw')}` },
      })
    })
    await waitFor(() => {
      expect(screen.queryByLabelText('Password')).toBeNull()
    })
  })
})
