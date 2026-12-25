import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { useAddQuickDatabase } from './useAddQuickDatabase'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

const app = { name: 'web', node_id: '', project_id: 'p1' }
const db = { engine: 'postgres', name: 'web-db' }

function setup(restartStatus = 202) {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : input.toString()
      if (init?.method !== 'POST') return Promise.resolve(Response.json([]))
      posts.push(url)
      if (url.endsWith('/restart') && restartStatus >= 400) {
        return Promise.resolve(
          Response.json(
            { error: 'node is offline' },
            { status: restartStatus },
          ),
        )
      }
      return Promise.resolve(Response.json({ name: 'web-db' }))
    }),
  )
  const client = new QueryClient()
  const { result } = renderHook(() => useAddQuickDatabase(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  return { posts, result }
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('useAddQuickDatabase', () => {
  it('restarts the app after the link only when asked', async () => {
    const { posts, result } = setup()
    await act(() => result.current.add(app, db))
    expect(posts.some((url) => url.endsWith('/restart'))).toBe(false)

    await act(() => result.current.add(app, db, { restart: true }))
    expect(posts.at(-2)).toContain('/apps/web/connections')
    expect(posts.at(-1)).toContain('/apps/web/restart')
  })

  it('offers the restart when the server refuses it', async () => {
    const add = vi.spyOn(toast, 'add')
    const { result } = setup(409)
    await act(() => result.current.add(app, db, { restart: true }))
    expect(add).toHaveBeenCalledOnce()
    expect(add.mock.calls[0]?.[0]).toMatchObject({
      type: 'warning',
      description: 'node is offline',
    })
  })
})
