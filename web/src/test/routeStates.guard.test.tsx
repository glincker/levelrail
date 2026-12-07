import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRouter,
  Outlet,
  type AnyRoute,
} from '@tanstack/react-router'
import { Suspense } from 'react'
import { BrandProvider } from '@/components/BrandProvider'
import { ThemeProvider } from '@/components/ThemeProvider'
import { RouteErrorFallback } from '@/components/RouteErrorFallback'
import { PageSpinner } from '@/components/ui/page-spinner'
import { AllI18n } from './allI18n'

// Every top-level list route must show a retryable error and a skeleton,
// never a blank screen, so a failing or slow API stays recoverable.
interface RouteCase {
  name: string
  load: () => Promise<{ Route: AnyRoute }>
  path: string
  /** Static hub with no required query: it must still render, never throw. */
  staticPage?: boolean
}

const ROUTES: RouteCase[] = [
  { name: 'apps', load: () => import('../routes/apps/index'), path: '/apps/' },
  {
    name: 'databases',
    load: () => import('../routes/databases/index'),
    path: '/databases/',
  },
  {
    name: 'domains',
    load: () => import('../routes/domains/index'),
    path: '/domains/',
  },
  {
    name: 'nodes',
    load: () => import('../routes/nodes/index'),
    path: '/nodes/',
  },
  {
    name: 'deployments',
    load: () => import('../routes/deployments'),
    path: '/deployments',
  },
  {
    name: 'backups',
    load: () => import('../routes/backups/index'),
    path: '/backups/',
  },
  { name: 'alerts', load: () => import('../routes/alerts'), path: '/alerts' },
  {
    name: 'storage',
    load: () => import('../routes/storage'),
    path: '/storage',
  },
  {
    name: 'certificates',
    load: () => import('../routes/domains/certificates'),
    path: '/domains/certificates',
  },
  {
    name: 'settings',
    load: () => import('../routes/settings/index'),
    path: '/settings/',
    staticPage: true,
  },
]

const SHELL_URL = /\/api\/v1\/(brand|(auth\/)?(session|me)|preferences)$/

function stubFetch(mode: 'error' | 'pending') {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    onchange: null,
    dispatchEvent: () => false,
  }))
  vi.stubGlobal(
    'EventSource',
    class {
      close() {}
      addEventListener() {}
      removeEventListener() {}
    },
  )
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const raw = input instanceof Request ? input.url : String(input)
      const url = raw.split('?')[0] as string
      const json = (status: number, body: unknown) =>
        Promise.resolve(
          new Response(JSON.stringify(body), {
            status,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      if (SHELL_URL.test(url)) {
        return json(200, /session|me/.test(url) ? { username: 'a' } : {})
      }
      if (mode === 'pending') return new Promise<Response>(() => undefined)
      return json(500, {
        error: 'internal failure',
        code: 'internal',
        request_id: 'req-fake',
      })
    }),
  )
}

async function mount(c: RouteCase) {
  const { Route } = await c.load()
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const route = Route.update({
    id: c.path,
    path: c.path,
    getParentRoute: () => root,
  } as never)
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: [c.path] }),
    context: { queryClient },
    defaultErrorComponent: RouteErrorFallback,
    defaultPendingComponent: PageSpinner,
    defaultPendingMs: 0,
    defaultPendingMinMs: 0,
  })
  render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>
          <BrandProvider>
            <Suspense fallback={null}>
              <RouterProvider router={router} />
            </Suspense>
          </BrandProvider>
        </ThemeProvider>
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  window.localStorage.clear()
})

describe.each(ROUTES)('$name route states', (c) => {
  it('shows an error alert with a retry control when the API fails', async () => {
    stubFetch('error')
    await mount(c)
    if (c.staticPage) {
      await waitFor(() => {
        expect(screen.getByRole('heading', { level: 1 })).toBeTruthy()
      })
      expect(screen.queryAllByRole('alert')).toHaveLength(0)
      return
    }
    await waitFor(
      () => {
        expect(screen.getAllByRole('alert').length).toBeGreaterThan(0)
        expect(
          screen.getAllByRole('button', { name: /retry|try again/i }).length,
        ).toBeGreaterThan(0)
      },
      { timeout: 4000 },
    )
  })

  it('shows a skeleton while the API is pending', async () => {
    stubFetch('pending')
    await mount(c)
    if (c.staticPage) {
      await waitFor(() => {
        expect(screen.getByRole('heading', { level: 1 })).toBeTruthy()
      })
      return
    }
    await waitFor(
      () => {
        const busy = document.body.querySelector(
          '[data-slot="skeleton"], [data-testid^="skeleton"], .animate-pulse, [aria-busy="true"], [role="status"]',
        )
        expect(busy).not.toBeNull()
      },
      { timeout: 4000 },
    )
    expect(screen.queryAllByRole('alert')).toHaveLength(0)
  })
})
