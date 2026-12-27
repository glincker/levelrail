import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredUsername, setStoredUsername } from '../lib/authStore'
import { Route as loginRoute } from './login'
import { Route as rootRoute } from './__root'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

const routeTree = rootRoute.addChildren([
  loginRoute.update({
    id: '/login',
    path: '/login',
    getParentRoute: () => rootRoute,
  } as never),
])

beforeEach(() => {
  window.localStorage.clear()
  clearStoredUsername()
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
  vi.stubGlobal(
    'EventSource',
    class {
      addEventListener() {}
      removeEventListener() {}
      close() {}
    },
  )
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      if (url.endsWith('/auth/setup-status')) {
        return Promise.resolve(
          new Response(JSON.stringify({ needs_setup: false })),
        )
      }
      const found = url.endsWith('/brand')
      return Promise.resolve(
        new Response(
          JSON.stringify(
            found
              ? { Name: 'Test Brand', ShortName: 'testbrand', LogoSVG: '' }
              : {},
          ),
          {
            status: found ? 200 : 404,
          },
        ),
      )
    }),
  )
})

afterEach(() => {
  clearStoredUsername()
  vi.unstubAllGlobals()
})

describe('sign-in success', () => {
  it('drops the sign-in form before the next route has loaded', async () => {
    const queryClient = createTestQueryClient()
    const router = createRouter({
      routeTree,
      context: { queryClient },
      history: createMemoryHistory({ initialEntries: ['/login'] }),
    })
    render(
      <AllI18n>
        <QueryClientProvider client={queryClient}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findByLabelText('Username')).toBeInTheDocument()

    // The window between a successful login and the navigation finishing.
    act(() => {
      setStoredUsername('dana')
    })

    expect(screen.queryByLabelText('Username')).not.toBeInTheDocument()
    expect(screen.getByText('Signing in...')).toHaveAttribute('role', 'status')
    expect(screen.queryByRole('main')).not.toBeInTheDocument()
  })
})
