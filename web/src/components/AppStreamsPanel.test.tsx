import { Suspense } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppStreamsPanel } from './AppStreamsPanel'
import { createTestQueryClient } from '@/test/testQueryClient'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppStreamsPanel', () => {
  it('prefills the container port and names who holds the host port', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.endsWith('/preflight')
          ? {
              checks: [
                { id: 'host_port', status: 'fail', reason: 'held by db' },
              ],
            }
          : url.endsWith('/apps/web')
            ? { name: 'web', port: 3000 }
            : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <Suspense fallback={null}>
          <AppStreamsPanel appName="web" />
        </Suspense>
      </QueryClientProvider>,
    )
    expect(await screen.findByDisplayValue('3000')).toBeTruthy()
    fireEvent.change(screen.getByLabelText(/hostPort/), {
      target: { value: '5432' },
    })
    expect(await screen.findByText('held by db')).toBeTruthy()
  })

  it('asks before it removes a stream', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : new Response(
              JSON.stringify([
                {
                  id: 's1',
                  app: 'web',
                  container_port: 5432,
                  host_port: 15432,
                  protocol: 'tcp',
                  created_at: '2026-01-01T00:00:00Z',
                },
              ]),
              { status: 200 },
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <Suspense fallback={null}>
          <AppStreamsPanel appName="web" />
        </Suspense>
      </QueryClientProvider>,
    )
    const deleted = () =>
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE')

    const [remove] = await screen.findAllByRole('button', {
      name: /remove\.trigger/,
    })
    fireEvent.click(remove!)
    expect(deleted()).toBe(false)
    fireEvent.click(
      screen.getByRole('button', { name: 'confirmRemove.confirm' }),
    )
    await waitFor(() => {
      expect(deleted()).toBe(true)
    })
  })
})
