import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Route } from '../routes/apps/index'

type Loader = (args: {
  context: { queryClient: QueryClient }
  deps: { status: null }
  location: { search: Record<string, unknown> }
}) => Promise<unknown>

describe('apps list loader', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders from the first page without waiting for counts or static sites', async () => {
    const seen: string[] = []
    vi.stubGlobal('fetch', (input: string) => {
      seen.push(input)
      if (!input.startsWith('/api/v1/apps?')) {
        return new Promise<Response>(() => undefined)
      }
      return Promise.resolve(
        new Response('[]', { headers: { 'X-Total-Count': '0' } }),
      )
    })
    const queryClient = new QueryClient()
    const loader = Route.options.loader as unknown as Loader
    await loader({
      context: { queryClient },
      deps: { status: null },
      location: { search: {} },
    })
    expect(seen).toHaveLength(3)
    queryClient.clear()
  }, 2000)
})
