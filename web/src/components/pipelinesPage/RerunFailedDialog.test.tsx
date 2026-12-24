import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { PipelineRerunEffects } from '../../types/pipelines'
import RerunFailedDialog from './RerunFailedDialog'
import { AllI18n } from '@/test/allI18n'

afterEach(() => vi.unstubAllGlobals())

const row = {
  id: 'r1',
  app: 'api',
  pipeline: 'ci',
  number: 4,
  status: 'failed',
  reason: 'registry unreachable',
  trigger: 'push',
  ref: 'main',
  approval_pending: false,
  hold_pending: false,
  can_decide: false,
}

function open(rerun: PipelineRerunEffects) {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(url)
        return Promise.resolve(Response.json({ status: 'retrying' }))
      }
      if (url.startsWith('/api/v1/pipeline-runs?')) {
        const created_at = new Date(Date.now() - 60000).toISOString()
        return Promise.resolve(
          Response.json({ runs: [{ ...row, created_at }] }),
        )
      }
      if (url === '/api/v1/environments') {
        return Promise.resolve(Response.json([]))
      }
      return Promise.resolve(
        Response.json({
          status: 'failed',
          jobs: [{ attempt: 1, steps: [{ kind: 'run' }] }],
          rerun,
        }),
      )
    }),
  )
  const root = createRootRoute({
    component: () => (
      <RerunFailedDialog unclear={new Set()} onClose={() => {}} />
    ),
  })
  const router = createRouter({
    routeTree: root,
    history: createMemoryHistory(),
  })
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return posts
}

describe('RerunFailedDialog', () => {
  it('ticks a run without effects and starts it once', async () => {
    const posts = open({ known: true })
    await screen.findByText('No deploy step')
    fireEvent.click(screen.getByRole('button', { name: 'Rerun 1 run' }))
    await screen.findByText('Started')
    expect(posts).toEqual([
      '/api/v1/apps/api/pipeline-runs/r1/rerun?failed=true',
    ])
  })

  it('leaves a test run that starts a deploy unticked and says why', async () => {
    open({
      known: true,
      targets: ['shop-prod'],
      hidden_targets: 2,
      starts: ['ship'],
      newer_deployment: true,
    })
    await screen.findByText('Its result can start other pipelines: ship')
    expect(
      screen.getByText('Can deploy to: shop-prod, apps you cannot see: 2'),
    ).toBeInTheDocument()
    expect(screen.getByText(/was deployed again/)).toBeInTheDocument()
    expect(screen.getByText(/run's old commit/)).toBeInTheDocument()
    expect(screen.queryByText('No deploy step')).toBeNull()
    expect(screen.getByRole('checkbox')).not.toBeChecked()
  })
})
