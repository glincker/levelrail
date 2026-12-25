import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../test/NewSurfacesProviders'
import { jsonResponse } from '../test/newSurfacesI18n'
import { BaseImageAutoRebuild } from './BaseImageAutoRebuild'

const canDeploy = vi.hoisted(() => ({ value: true }))
vi.mock('../hooks/useCanDeploy', () => ({
  useCanDeploy: () => canDeploy.value,
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

function show(respond: (init?: RequestInit) => Response) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(respond(init)),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <NewSurfacesProviders>
      <BaseImageAutoRebuild appName="web" />
    </NewSurfacesProviders>,
  )
  return fetchMock
}

beforeEach(() => {
  canDeploy.value = true
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BaseImageAutoRebuild', () => {
  it('is off until switched on, then says what it waits for', async () => {
    const fetchMock = show((init) =>
      jsonResponse(
        init?.method === 'PUT'
          ? { enabled: true, blocked: 'frozen', health_minutes: 10 }
          : { enabled: false, blocked: 'frozen', health_minutes: 10 },
      ),
    )
    const toggle = await screen.findByRole('switch')
    expect(toggle).not.toBeChecked()
    expect(screen.queryByText(/deploy freeze/)).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(await screen.findByText(/deploy freeze/)).toBeInTheDocument()
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put?.[1]?.body).toBe(JSON.stringify({ enabled: true }))
  })

  it('shows a rollback and stays read only without deploy access', async () => {
    canDeploy.value = false
    show(() =>
      jsonResponse({
        enabled: true,
        window_cron: '15 2 * * 1',
        window_minutes: 30,
        health_minutes: 10,
        last_run: {
          status: 'rolled_back',
          reason: 'unhealthy',
          started_at: '2026-12-01T03:00:00Z',
        },
      }),
    )
    expect(await screen.findByRole('switch')).toHaveAttribute(
      'aria-disabled',
      'true',
    )
    expect(screen.getByRole('combobox')).toBeDisabled()
    expect(screen.getByRole('combobox')).toHaveValue('15 2 * * 1')
    expect(screen.getByRole('status')).toHaveTextContent(/restored/)
  })

  it('offers a retry when it cannot load', async () => {
    const fetchMock = show(() => new Response('{}', { status: 500 }))
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  })
})
