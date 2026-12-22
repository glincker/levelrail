import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { NodeResource } from '../../../types/nodeDetail'
import { ServerCardActions } from './ServerCardActions'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
}))

const node = {
  id: 'b',
  name: 'beta',
  is_local: false,
  status: 'online',
  schedulable: true,
} as NodeResource

function stubFetch(points: { value: number }[]) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const url = input
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      const body = url.includes('/metrics')
        ? { metric: 'x', points, resource_count: 1 }
        : url.includes('/drain-plan')
          ? { items: [], moves: 0, stays: 0 }
          : url.endsWith('/api/v1/nodes')
            ? [node]
            : node
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  return calls
}

const view = () =>
  renderWithQueryI18n(
    <ServerCardActions node={node} total={3} canPause canDrain />,
  )

afterEach(() => vi.unstubAllGlobals())

describe('ServerCardActions', () => {
  it('draws no chart without metrics', async () => {
    const calls = stubFetch([])
    view()
    await waitFor(() =>
      expect(calls.filter((c) => c.includes('/metrics'))).toHaveLength(2),
    )
    expect(screen.queryByRole('img', { name: /trend/ })).toBeNull()
  })

  it('draws the trend once there are samples', async () => {
    stubFetch([{ value: 10 }, { value: 40 }])
    view()
    expect(
      await screen.findByRole('img', { name: 'Container CPU trend, now 40%' }),
    ).toBeTruthy()
  })

  it('opens the drain plan first and starts nothing', async () => {
    const calls = stubFetch([])
    view()
    fireEvent.click(screen.getByRole('button', { name: 'Drain' }))
    await waitFor(() =>
      expect(calls.some((c) => c.includes('/nodes/b/drain-plan'))).toBe(true),
    )
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
  })

  it('previews a pause before sending it', async () => {
    const calls = stubFetch([])
    view()
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }))
    expect(await screen.findByText(/keep running: 3/)).toBeTruthy()
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
  })
})
