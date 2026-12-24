import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import type { ScheduledTask } from '../../types/scheduledTasks'
import { JobsBulkToggleDialog, type BulkJobsMode } from './JobsBulkToggleDialog'

afterEach(() => {
  clearStoredUsername()
  window.localStorage.clear()
  vi.unstubAllGlobals()
})

function job(n: number, over: Partial<ScheduledTask> = {}): ScheduledTask {
  return {
    id: `j${n}`,
    service_name: 'web',
    name: `job-${n}`,
    command: ['true'],
    schedule: '0 3 * * *',
    enabled: true,
    concurrency_policy: 'forbid',
    consecutive_failures: 0,
    created_at: '2026-09-01T10:00:00Z',
    updated_at: '2026-09-01T10:00:00Z',
    ...over,
  }
}

function fakeJobs(initial: ScheduledTask[], refuse: string[] = []) {
  let jobs = initial
  const posts: string[] = []
  const fetch = vi.fn((input: string, init?: RequestInit) => {
    if (init?.method !== 'POST') {
      return Promise.resolve(new Response(JSON.stringify(jobs)))
    }
    const [, jobId, action] = /jobs\/([^/]+)\/(enable|disable)$/.exec(input)!
    posts.push(`${action} ${jobId}`)
    if (refuse.includes(jobId!)) {
      return Promise.resolve(
        new Response(JSON.stringify({ error: 'exec is disabled' }), {
          status: 403,
        }),
      )
    }
    jobs = jobs.map((j) =>
      j.id === jobId
        ? {
            ...j,
            enabled: action === 'enable',
            updated_at: '2026-09-02T10:00:00Z',
          }
        : j,
    )
    return Promise.resolve(
      new Response(JSON.stringify(jobs.find((j) => j.id === jobId))),
    )
  })
  // Someone else edits a job between two reads.
  const touch = (jobId: string) => {
    jobs = jobs.map((j) =>
      j.id === jobId ? { ...j, updated_at: '2026-09-03T10:00:00Z' } : j,
    )
  }
  return { fetch, posts, touch }
}

async function open(api: ReturnType<typeof fakeJobs>, mode: BulkJobsMode) {
  setStoredUsername('dana')
  vi.stubGlobal('fetch', api.fetch)
  const root = createRootRoute()
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <JobsBulkToggleDialog
        appName="web"
        initialMode={mode}
        jobLabel={(j) => j.name ?? j.id}
        onClose={() => {}}
        onSeeRuns={() => {}}
      />
    ),
  })
  const pages = ['/other', '/login'].map((path) =>
    createRoute({ getParentRoute: () => root, path, component: () => null }),
  )
  const router = createRouter({
    routeTree: root.addChildren([index, ...pages]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  const client = createTestQueryClient()
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return { user: userEvent.setup(), router, client }
}

const nine = () =>
  Array.from({ length: 9 }, (_, i) => job(i + 1, { enabled: i >= 2 }))

describe('JobsBulkToggleDialog', () => {
  it('pauses the jobs that are on and resumes only those', async () => {
    const api = fakeJobs(nine(), ['j5'])
    const { user } = await open(api, 'pause')

    await user.click(
      await screen.findByRole('button', { name: 'Pause 7 jobs' }),
    )
    expect(await screen.findByText('Paused 6 jobs.')).toBeInTheDocument()
    expect(screen.getByText('Not confirmed: job-5')).toBeInTheDocument()
    expect(screen.getByText('Refused: exec is disabled')).toBeInTheDocument()

    const resume = screen.getByRole('button', { name: 'Resume these 6' })
    await waitFor(() => expect(resume).toBeEnabled())
    await user.click(resume)
    await user.click(
      await screen.findByRole('button', { name: 'Turn on 6 jobs' }),
    )
    expect(await screen.findByText('Turned on 6 jobs.')).toBeInTheDocument()
    expect(api.posts.filter((p) => p.startsWith('enable'))).toEqual(
      [3, 4, 6, 7, 8, 9].map((n) => `enable j${n}`),
    )
  })

  it('ticks nothing when this browser has no pause list', async () => {
    const api = fakeJobs(nine())
    await open(api, 'enable')

    expect(
      await screen.findByText(/no list of paused jobs/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Turn on 0 jobs' }),
    ).toBeDisabled()
    expect(api.posts).toEqual([])
  })

  it('leaves a job unticked when it changed since the pause', async () => {
    window.localStorage.setItem(
      'jobs.paused.v1:dana:web',
      JSON.stringify({
        j1: { at: '2026-09-01T10:00:00Z', updatedAt: 'older' },
        j2: {
          at: '2026-09-01T10:00:00Z',
          updatedAt: '2026-09-01T10:00:00Z',
        },
      }),
    )
    await open(fakeJobs(nine()), 'enable')

    expect(
      await screen.findByRole('button', { name: 'Turn on 1 job' }),
    ).toBeEnabled()
    expect(screen.getByRole('checkbox', { name: 'job-1' })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'job-2' })).toBeChecked()
  })

  it('names running jobs and warns about app.yaml jobs', async () => {
    await open(
      fakeJobs([
        job(1, { running_since: '2026-09-01T10:00:00Z' }),
        job(2, { source: 'spec' }),
      ]),
      'pause',
    )

    expect(
      await screen.findByText('Running now and will keep running: job-1'),
    ).toBeInTheDocument()
    expect(
      screen.getByText(/the next deploy sets them back/),
    ).toBeInTheDocument()
  })

  it('skips a job changed after it was shown and drops its tick', async () => {
    const api = fakeJobs(nine())
    const { user, client } = await open(api, 'enable')

    await user.click(await screen.findByRole('checkbox', { name: 'job-1' }))
    await user.click(screen.getByRole('checkbox', { name: 'job-2' }))
    api.touch('j1')
    await client.invalidateQueries()
    await waitFor(() =>
      expect(screen.getByRole('checkbox', { name: 'job-1' })).not.toBeChecked(),
    )

    api.touch('j2')
    await user.click(screen.getByRole('button', { name: 'Turn on 1 job' }))
    expect(
      await screen.findByText('Changed since, check it'),
    ).toBeInTheDocument()
    expect(api.posts).toEqual([])
  })

  it("does not tick another user's pause list", async () => {
    window.localStorage.setItem(
      'jobs.paused.v1:lee:web',
      JSON.stringify({
        j1: {
          at: '2026-09-01T10:00:00Z',
          updatedAt: '2026-09-01T10:00:00Z',
        },
      }),
    )
    await open(fakeJobs(nine()), 'enable')

    expect(
      await screen.findByRole('button', { name: 'Turn on 0 jobs' }),
    ).toBeDisabled()
  })

  it('keeps a job found off after an unclear pause out of the list', async () => {
    const api = fakeJobs([job(1)])
    const real = api.fetch.getMockImplementation()!
    api.fetch.mockImplementation(async (input, init) => {
      const res = await real(input, init)
      return init?.method === 'POST' ? new Response('', { status: 502 }) : res
    })
    const { user } = await open(api, 'pause')

    await user.click(await screen.findByRole('button', { name: 'Pause 1 job' }))
    expect(await screen.findByText(/cannot tell/)).toBeInTheDocument()
    expect(screen.getByText('Not confirmed: job-1')).toBeInTheDocument()
    expect(window.localStorage.getItem('jobs.paused.v1:dana:web')).toBeNull()
  })

  async function startHeldRun() {
    const api = fakeJobs([job(1), job(2)])
    const real = api.fetch.getMockImplementation()!
    let release = () => {}
    const held = new Promise<void>((resolve) => {
      release = resolve
    })
    api.fetch.mockImplementation(async (input, init) => {
      const res = await real(input, init)
      if (init?.method === 'POST') await held
      return res
    })
    const opened = await open(api, 'pause')
    await opened.user.click(
      await screen.findByRole('button', { name: 'Pause 2 jobs' }),
    )
    await waitFor(() => expect(api.posts).toHaveLength(1))
    return { api, release, ...opened }
  }

  it('asks before leaving mid-run and sends nothing more', async () => {
    const { api, release, user, router } = await startHeldRun()

    void router.navigate({ href: '/other' })
    await user.click(
      await screen.findByRole('button', { name: 'Stop and leave' }),
    )
    release()
    await waitFor(() => expect(router.state.location.pathname).toBe('/other'))
    expect(api.posts).toEqual(['disable j1'])
  })

  it('lets an ended session reach sign in mid-run', async () => {
    const { api, release, router } = await startHeldRun()

    await router.navigate({ to: '/login' })
    release()
    expect(router.state.location.pathname).toBe('/login')
    expect(
      screen.queryByText('Jobs are still changing'),
    ).not.toBeInTheDocument()
    expect(api.posts).toEqual(['disable j1'])
  })
})
