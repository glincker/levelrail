import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StaleFixError } from '../lib/diagnosisFix'
import { useConnectDatabaseFix } from './diagnosis'

function setup(env: Record<string, string>) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          init?.method === 'POST' ? {} : { name: 'web', image: 'web:1', env },
        ),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient()
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  const { result } = renderHook(() => useConnectDatabaseFix('web'), {
    wrapper,
  })
  const posts = () =>
    fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')
  return { connect: result.current.mutateAsync, posts }
}

const input = {
  database: 'main',
  envVar: 'DATABASE_URL',
  shown: { kind: 'none' } as const,
  redeploy: false,
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useConnectDatabaseFix', () => {
  it('connects under the variable that was shown', async () => {
    const { connect, posts } = setup({})
    await connect(input)
    expect(posts()).toHaveLength(1)
    expect(posts().at(0)?.at(0)).toBe('/api/v1/apps/web/connections')
  })

  it('refuses when the variable changed after it was shown', async () => {
    const { connect, posts } = setup({ DATABASE_URL: 'postgres://h/db' })
    await expect(connect(input)).rejects.toThrow(StaleFixError)
    expect(posts()).toHaveLength(0)
  })
})
