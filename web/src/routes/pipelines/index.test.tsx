import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Route } from './index'
import type {
  PipelineRunRow,
  PipelineRunRowsPage,
  PipelineSummary,
} from '../../types/pipelineOverview'
import type { Brand } from '../../types/brand'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: '',
    PrimaryColor: '#000000',
    LogoSVG: '',
    DocsURL: '',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

// Run filters live in the URL, so the mocked search has to keep what navigate sets.
const url = vi.hoisted(() => ({
  search: {},
  listeners: new Set<() => void>(),
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  const { useSyncExternalStore } = await import('react')
  return {
    ...actual,
    useNavigate: () => (to: { search?: Record<string, unknown> }) => {
      url.search = to.search ?? {}
      url.listeners.forEach((listener) => listener())
    },
    useSearch: () =>
      useSyncExternalStore(
        (listener) => {
          url.listeners.add(listener)
          return () => url.listeners.delete(listener)
        },
        () => url.search,
      ),
    Link: ({ to, children }: { to?: string; children?: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
  }
})

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 44,
    measureElement: () => undefined,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: index,
        start: index * 44,
      })),
  }),
}))

function row(over: Partial<PipelineRunRow>): PipelineRunRow {
  return {
    id: 'r1',
    app: 'web',
    pipeline: 'ci',
    number: 1,
    status: 'succeeded',
    trigger: 'push',
    created_at: new Date().toISOString(),
    approval_pending: false,
    hold_pending: false,
    can_decide: false,
    ...over,
  }
}

const SUMMARY: PipelineSummary = {
  running: 2,
  succeeded_24h: 3,
  failed_24h: 1,
  cancelled_24h: 0,
  waiting_approval: 1,
  held: 0,
  success_rate_24h: 0.75,
}

interface Fixture {
  runs: PipelineRunRow[]
  requests: string[]
  posts: string[]
}

function stubApi(fx: Fixture) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url =
        typeof input === 'string'
          ? input
          : input instanceof URL
            ? input.href
            : input.url
      fx.requests.push(url)
      const json = (body: unknown) =>
        Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
      if (init?.method === 'POST') {
        fx.posts.push(url)
        return json({ id: 'new', name: 'health-check' })
      }
      if (url.startsWith('/api/v1/pipelines/summary')) {
        return json(SUMMARY)
      }
      if (url === '/api/v1/projects') {
        return json([{ id: 'p1', name: 'shop' }])
      }
      if (url.startsWith('/api/v1/projects/')) {
        return json([])
      }
      if (url.startsWith('/api/v1/pipelines/templates')) {
        return json([])
      }
      if (url.startsWith('/api/v1/users')) {
        return json([])
      }
      if (url.startsWith('/api/v1/apps')) {
        return json([{ name: 'web' }, { name: 'api' }])
      }
      const params = new URL(url, 'http://x').searchParams
      const status = params.get('status')
      const runs = fx.runs.filter((r) => {
        if (status === 'waiting_approval') return r.approval_pending
        if (status === 'held') return r.hold_pending
        if (status) return r.status === status
        return true
      })
      const page: PipelineRunRowsPage = { runs }
      return json(page)
    }),
  )
}

function renderPage() {
  const Page = Route.options.component!
  const client = createTestQueryClient()
  return render(
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  url.search = {}
  vi.unstubAllGlobals()
})

describe('Pipelines page', () => {
  it('offers templates that fit the scope and no app runs', async () => {
    stubApi({ runs: [], requests: [], posts: [] })
    renderPage()
    expect(await screen.findByText('page.noAppRuns')).toBeTruthy()
    expect(screen.getByText('page.templates.health-check.title')).toBeTruthy()
    await userEvent.click(screen.getByRole('radio', { name: 'page.scope.app' }))
    expect(screen.queryByText('page.templates.health-check.title')).toBeNull()
  })

  it('creates a project pipeline from a template and runs it', async () => {
    const fx: Fixture = { runs: [], requests: [], posts: [] }
    stubApi(fx)
    renderPage()
    await userEvent.click(
      await screen.findByText('page.templates.health-check.title'),
    )
    const submit = await screen.findByRole('button', {
      name: 'page.createAndRun',
    })
    await waitFor(() => expect(submit).toHaveProperty('disabled', false))
    await userEvent.click(submit)
    await waitFor(() =>
      expect(fx.posts).toEqual([
        '/api/v1/projects/p1/scoped-pipelines',
        '/api/v1/projects/p1/scoped-pipelines/health-check/runs',
      ]),
    )
  })

  it('renders summary tiles and runs when populated', async () => {
    stubApi({
      runs: [
        row({ id: 'a', number: 7, status: 'running' }),
        row({ id: 'b', number: 8, app: 'api', pipeline: 'release' }),
      ],
      requests: [],
      posts: [],
    })
    renderPage()
    expect(await screen.findByText('api')).toBeTruthy()
    expect(screen.getByText('75%')).toBeTruthy()
    expect(screen.getByText('Failed (24h)')).toBeTruthy()
    expect(screen.getByText(/ci #7/)).toBeTruthy()
    expect(screen.queryByText('attention.title')).toBeNull()
  })

  it('shows the attention strip and posts an approval inline', async () => {
    const fx: Fixture = {
      runs: [
        row({
          id: 'gate',
          number: 4,
          status: 'waiting_approval',
          approval_pending: true,
          approval_id: 9,
          can_decide: true,
        }),
        row({
          id: 'bad',
          number: 5,
          status: 'failed',
          reason: 'job test failed',
        }),
      ],
      requests: [],
      posts: [],
    }
    stubApi(fx)
    renderPage()
    expect(await screen.findByText('attention.title')).toBeTruthy()
    expect(screen.getByText('job test failed')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'attention.approve' }),
    )
    await waitFor(() =>
      expect(fx.posts).toContain(
        '/api/v1/apps/web/pipeline-runs/gate/approvals/9',
      ),
    )
  })

  it('hides approve and reject when the caller cannot decide', async () => {
    stubApi({
      runs: [
        row({
          id: 'held',
          status: 'queued',
          hold_pending: true,
          can_decide: false,
        }),
      ],
      requests: [],
      posts: [],
    })
    renderPage()
    expect(await screen.findByText('attention.title')).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'attention.approve' }),
    ).toBeNull()
  })

  it('shows a failed project list with Retry, never needProject', async () => {
    stubApi({ runs: [], requests: [], posts: [] })
    const ok = fetch
    let failing = true
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        failing && input === '/api/v1/projects'
          ? Promise.resolve(
              new Response(JSON.stringify({ error: 'projects broke' }), {
                status: 500,
              }),
            )
          : ok(input, init),
      ),
    )
    renderPage()
    expect(await screen.findByText('projects broke')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('radio', { name: 'page.scope.project' }),
    )
    expect(screen.queryByText('page.needProject')).toBeNull()
    failing = false
    await userEvent.click(screen.getByRole('button', { name: 'actions.retry' }))
    await waitFor(() => expect(screen.queryByText('projects broke')).toBeNull())
    expect(screen.getByRole('combobox')).toBeTruthy()
  })

  it('sends the pipeline filter to the API', async () => {
    const fx: Fixture = {
      runs: [row({ id: 'a' }), row({ id: 'b', status: 'failed', number: 2 })],
      requests: [],
      posts: [],
    }
    stubApi(fx)
    renderPage()
    await screen.findByText(/ci #1/)
    await userEvent.type(screen.getByLabelText('Pipeline name'), 'ci')
    await waitFor(() =>
      expect(fx.requests.some((u) => u.includes('pipeline=ci'))).toBe(true),
    )
  })
})
