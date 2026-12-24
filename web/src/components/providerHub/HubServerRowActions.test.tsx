import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { HubServer } from '@/lib/providerHub'
import { HubServerRowActions } from './HubServerRowActions'

const root = vi.hoisted(() => ({ value: true }))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))

const server = (over: Partial<HubServer> = {}): HubServer => ({
  provisionId: 'p1',
  name: 'web-1',
  region: 'fr',
  size: 'S',
  state: 'unknown_outcome',
  hourlyPriceMicros: 1,
  currency: 'EUR',
  createdAt: '',
  releasedAt: '',
  actor: '',
  countedInBudget: true,
  ...over,
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  root.value = true
})

describe('HubServerRowActions', () => {
  it('asks for the console check when the server does, then forces', async () => {
    const fetchMock = vi
      .fn<(url: string, init?: RequestInit) => Promise<Response>>()
      .mockResolvedValueOnce(
        json(
          { error: 'check the console', code: 'console_check_required' },
          409,
        ),
      )
      .mockResolvedValueOnce(json({ id: 'p1', status: 'destroyed' }))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<HubServerRowActions server={server()} />)

    fireEvent.click(screen.getByRole('button', { name: 'Confirm gone' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm gone' }))
    expect(await screen.findByText('check the console')).toBeTruthy()
    const submit = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Confirm gone',
    })
    expect(submit.disabled).toBe(true)
    fireEvent.click(screen.getByRole('checkbox'))
    fireEvent.click(submit)

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
    expect(fetchMock.mock.calls[0]?.[1]?.body).toBeUndefined()
    expect(fetchMock.mock.calls[1]).toEqual([
      '/api/v1/node-provisions/p1/confirm-gone',
      expect.objectContaining({ body: '{"force_console_checked":true}' }),
    ])
  })

  it('offers destroy when the server turns out to exist', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ id: 'p1', status: 'failed' }))),
    )
    renderWithQueryI18n(<HubServerRowActions server={server()} />)
    expect(screen.queryByRole('button', { name: 'Destroy' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm gone' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm gone' }))
    expect(await screen.findByText(/still exists/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Destroy' })).toBeTruthy()
  })

  it('offers destroy only on counted failed rows and nothing to non root', () => {
    renderWithQueryI18n(
      <HubServerRowActions server={server({ state: 'failed' })} />,
    )
    expect(screen.getByRole('button', { name: 'Destroy' })).toBeTruthy()
    cleanup()
    renderWithQueryI18n(
      <HubServerRowActions
        server={server({ state: 'failed', countedInBudget: false })}
      />,
    )
    expect(screen.queryByRole('button')).toBeNull()
    cleanup()
    root.value = false
    renderWithQueryI18n(<HubServerRowActions server={server()} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('does not call a 202 destroyed, and checks again without force', async () => {
    let status = 'destroying'
    const deletes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'DELETE') {
          deletes.push(url)
          status = 'destroying'
          return Promise.resolve(json({ id: 'p1', status }, 202))
        }
        return Promise.resolve(json([{ id: 'p1', status }]))
      }),
    )
    renderWithQueryI18n(
      <HubServerRowActions server={server({ state: 'active' })} />,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Check again' }))
    await waitFor(() => {
      expect(deletes).toEqual(['/api/v1/node-provisions/p1'])
    })
    expect(screen.getByText(/still being removed/)).toBeTruthy()
  })

  it.each([
    ['the node still runs workloads, drain it or pass force=true', 1],
    ['the create outcome is unknown and no server id was recorded', 0],
  ])('offers force only for workloads: %s', async (error, boxes) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error }, 409))),
    )
    renderWithQueryI18n(
      <HubServerRowActions server={server({ state: 'failed' })} />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Destroy' }))
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'web-1' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Destroy/ }))
    expect(await screen.findByText(error)).toBeTruthy()
    expect(screen.queryAllByRole('checkbox')).toHaveLength(boxes)
  })
})
