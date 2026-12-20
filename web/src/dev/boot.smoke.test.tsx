import { act, render, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  RouterProvider,
  createMemoryHistory,
  createRouter,
} from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { bootSession } from '../lib/authBoot'
import { AllI18n } from '../test/allI18n'
import { LazyRouteErrorFallback } from '../components/LazyRouteErrorFallback'
import { PageSpinner } from '../components/ui/page-spinner'
import { routeTree } from '../routeTree.gen'
import {
  createScenarioFetch,
  resetUnmockedReads,
  unmockedReads,
} from './interceptor'
import {
  installEventSourceGuard,
  installWebSocketGuard,
  installXhrGuard,
} from './guards'
import { buildScenario, type ScenarioName } from './fixtures/scenarios'

const SCENARIOS: ScenarioName[] = ['rich', 'empty', 'stress', 'single']
const ROUTES = [
  '/',
  '/nodes',
  '/apps',
  '/domains',
  '/deployments',
  '/databases',
  '/projects',
]
const SETTLE_MS = 400
// Lazy overview cards load their chunks after the first idle moment.
const OVERVIEW_SETTLE_MS = 2500
const IDLE_TIMEOUT_MS = 4000

// jsdom has no EventSource; the guard needs a real constructor to wrap.
class StubEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
}

// jsdom lacks these browser APIs, which the shell reads on mount.
function stubBrowserApis() {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    onchange: null,
    dispatchEvent: () => false,
  }))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  if (typeof window.EventSource === 'undefined')
    vi.stubGlobal('EventSource', StubEventSource)
}

function describeArg(x: unknown): string {
  if (typeof x === 'string') return x
  if (typeof x === 'object' && x !== null && 'message' in x)
    return String(x.message)
  return ''
}

// Boots the real route tree the way main.tsx does: dev guards, session probe, then the router.
async function bootRoute(
  scenario: ScenarioName,
  path: string,
  appName = '',
  settleMs = SETTLE_MS,
) {
  const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  const data = buildScenario(scenario)
  stubBrowserApis()
  window.fetch = createScenarioFetch({
    scenario,
    data,
    base: () => Promise.reject(new Error('fetch outside the scenario')),
    onMutation: () => undefined,
  })
  const restore = [
    installXhrGuard(() => undefined),
    installWebSocketGuard(),
    installEventSourceGuard(),
  ]
  await bootSession(() => Promise.resolve())
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createRouter({
    routeTree,
    context: { queryClient: qc },
    history: createMemoryHistory({
      initialEntries: [path.replace(':app', encodeURIComponent(appName))],
    }),
    defaultErrorComponent: LazyRouteErrorFallback,
    defaultPendingComponent: PageSpinner,
  })
  const view = render(
    <AllI18n>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  await act(async () => {
    await new Promise((r) => setTimeout(r, settleMs))
  })
  await waitFor(() => expect(qc.isFetching()).toBe(0), {
    timeout: IDLE_TIMEOUT_MS,
  })
  const logged = errors.mock.calls.map((c) => c.map(describeArg).join(' '))
  return { view, logged, restore }
}

describe('scenario boot', () => {
  const realFetch = window.fetch.bind(window)
  let restore: Array<() => void> = []

  beforeEach(() => {
    resetUnmockedReads()
    vi.spyOn(console, 'warn').mockImplementation(() => undefined)
  })
  afterEach(() => {
    window.fetch = realFetch
    restore.forEach((fn) => fn())
    restore = []
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  const cases = SCENARIOS.flatMap((s) =>
    ROUTES.map((r) => [s, r] as [ScenarioName, string]),
  )

  it.each(cases)(
    '%s %s mounts without a crash, a console error or an unmocked read',
    async (scenario, route) => {
      const run = await bootRoute(scenario, route)
      restore = run.restore
      expect(run.view.queryByText('Something went wrong')).toBeNull()
      expect(unmockedReads().join(' ')).toBe('')
      expect(run.logged.join(' | ')).toBe('')
    },
  )

  it('mounts an app overview from the rich fixtures', async () => {
    const name = buildScenario('rich').apps[0]?.name ?? ''
    const run = await bootRoute(
      'rich',
      '/apps/:app/overview',
      name,
      OVERVIEW_SETTLE_MS,
    )
    restore = run.restore
    expect(run.view.queryByText('Something went wrong')).toBeNull()
    expect(unmockedReads().join(' ')).toBe('')
    expect(run.logged.join(' | ')).toBe('')
  })
})
