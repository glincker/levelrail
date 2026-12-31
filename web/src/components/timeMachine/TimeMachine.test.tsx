import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { renderInRouter } from '@/test/renderInRouter'
import { RestoreDialog } from './RestoreDialog'
import { TimeMachineView } from './TimeMachineView'

vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: true, failed: false, retry: vi.fn() }),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

const restorePlan = (hash: string) => ({
  plan: {
    hash,
    changes: [
      {
        kind: 'App',
        name: 'web',
        action: 'update',
        kept: [
          { path: 'domains[shop.example.com]', op: 'keep' },
          { path: 'volumes.data', op: 'keep' },
        ],
      },
    ],
    summary: { create: 0, update: 1, delete: 0, noop: 0, error: 0 },
  },
  notes: [{ code: 'env_missing', kind: 'App', name: 'web', detail: 'API_URL' }],
  created_since: [{ kind: 'Database', name: 'redis' }],
})

function renderDialog() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <RestoreDialog
          snapshotId={4}
          resources={[]}
          onClose={vi.fn()}
          onShowPoint={vi.fn()}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('restore dialog', () => {
  it('needs a plan before confirm and shows what to know first', async () => {
    let release: (r: Response) => void = () => {}
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        url.endsWith('/plan')
          ? new Promise<Response>((resolve) => {
              release = resolve
            })
          : json({ error: 'not found' }, 404),
      ),
    )
    renderDialog()
    const confirm = await screen.findByRole('button', { name: 'Restore' })
    expect(confirm.hasAttribute('disabled')).toBe(true)
    release(new Response(JSON.stringify(restorePlan('h1'))))
    expect(await screen.findByText(/API_URL/)).toBeTruthy()
    expect(screen.getByText('Database/redis')).toBeTruthy()
    expect(
      screen.getByText(/domain shop\.example\.com, volume data/),
    ).toBeTruthy()
    await waitFor(() => {
      expect(
        screen
          .getByRole('button', { name: 'Restore' })
          .hasAttribute('disabled'),
      ).toBe(false)
    })
  })

  it('makes the plan again when the server refuses the hash', async () => {
    let plans = 0
    const sent: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/plan')) {
          plans += 1
          return json(restorePlan(`h${plans}`))
        }
        if (!url.endsWith('/restore')) return json({ error: 'gone' }, 404)
        sent.push(init?.body as string)
        return json({ error: 'the plan changed', code: 'plan_stale' }, 409)
      }),
    )
    renderDialog()
    await screen.findByText(/API_URL/)
    fireEvent.click(screen.getByRole('button', { name: 'Restore' }))
    expect(await screen.findByText(/the plan was made again/)).toBeTruthy()
    await waitFor(() => {
      expect(plans).toBe(2)
    })
    expect(sent).toEqual([
      JSON.stringify({ resources: [], expected_plan_hash: 'h1' }),
    ])
  })
})

describe('time machine page', () => {
  it('warns when recording is failing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        json({
          enabled: true,
          keep_days: 90,
          items: [],
          last_error: { at: '2026-12-29T14:02:00Z', message: 'disk is full' },
        }),
      ),
    )
    await renderInRouter(
      <TimeMachineView tab="change" onSelect={vi.fn()} onTab={vi.fn()} />,
      createTestQueryClient(),
    )
    expect(
      await screen.findByText(/Recording is failing since .*disk is full/),
    ).toBeTruthy()
  })

  it('puts a removed app back from the point before the change', async () => {
    const point = (id: number) => ({
      id,
      at: `2026-12-29T1${id}:00:00Z`,
      pinned: false,
      changes: { added: 0, changed: 0, removed: id === 4 ? 1 : 0 },
    })
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        if (url.includes('before=4'))
          return json({ enabled: true, keep_days: 90, items: [point(3)] })
        if (url === '/api/v1/time-machine/3/diff?to=4')
          return json({ items: [{ op: 'removed', kind: 'App', name: 'web' }] })
        if (url === '/api/v1/time-machine/3/plan')
          return json(restorePlan('h1'))
        if (url === '/api/v1/time-machine/3') return json(point(3))
        if (url === '/api/v1/time-machine/4') return json(point(4))
        return json({ enabled: true, keep_days: 90, items: [point(4)] })
      }),
    )
    await renderInRouter(
      <TimeMachineView
        selectedId={4}
        tab="change"
        onSelect={vi.fn()}
        onTab={vi.fn()}
      />,
      createTestQueryClient(),
    )
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Put web back to before this change',
      }),
    )
    await waitFor(() => {
      expect(urls).toContain('/api/v1/time-machine/3/plan')
    })
    expect(urls).not.toContain('/api/v1/time-machine/4/plan')
    expect(await screen.findByText(/^Restore web to /)).toBeTruthy()
  })

  it('shows a failed load with a retry, never an empty history', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => json({ error: 'disk is gone' }, 500)),
    )
    await renderInRouter(
      <TimeMachineView tab="change" onSelect={vi.fn()} onTab={vi.fn()} />,
      createTestQueryClient(),
    )
    expect(await screen.findByText('Could not load the history.')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
    expect(screen.queryByText('No points yet')).toBeNull()
  })
})
