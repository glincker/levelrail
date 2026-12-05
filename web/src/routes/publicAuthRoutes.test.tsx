import {
  createMemoryHistory,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredUsername } from '../lib/authStore'
import { Route as rootRoute } from './__root'
import { createTestQueryClient } from '@/test/testQueryClient'

const PUBLIC_AUTH_PATHS = [
  '/forgot-password',
  '/reset-password',
  '/accept-invite',
]

// routeTree.gen.ts is gitignored, so build a small tree of the pages under test.
const routeTree = rootRoute.addChildren(
  ['/login', ...PUBLIC_AUTH_PATHS].map((path) =>
    createRoute({ getParentRoute: () => rootRoute, path }),
  ),
)

beforeEach(() => {
  clearStoredUsername()
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('{}', { status: 404 }))),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('public auth routes with empty storage', () => {
  it.each(PUBLIC_AUTH_PATHS)('%s is not bounced to sign in', async (path) => {
    const router = createRouter({
      routeTree,
      context: { queryClient: createTestQueryClient() },
      history: createMemoryHistory({ initialEntries: [path] }),
    })
    await router.load()
    expect(router.state.location.pathname).toBe(path)
  })
})
