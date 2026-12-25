import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { UnusedReportPanel } from './UnusedReportPanel'

// Read once when the module loads, so it is set before the imports.
vi.hoisted(() => {
  vi.stubEnv('VITE_DB_RETIRE_POLL_MS', '1')
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

const database = {
  name: 'old-db',
  engine: 'postgres',
  version: '17',
  quiet_days: 30,
  why: 'no app uses it',
  plan_id: 'p1',
}

interface Opts {
  report?: object
  secondReport?: object
  targets?: object[]
  backup?: 'succeeded' | 'failed'
  /** Status of the first read of the backup after it started. */
  firstPoll?: number
  stop?: () => Response
  stateAfter?: boolean
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function server(opts: Opts = {}) {
  const calls: { method: string; url: string; body: string }[] = []
  const report = { databases: [database], total: 0, ...opts.report }
  let reads = 0
  let polls = 0
  const record = {
    id: 'b1',
    resource_kind: 'database',
    database_name: 'old-db',
    target_id: 't1',
    started_at: '2026-12-24T00:00:00Z',
  }
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    calls.push({ method, url, body: (init?.body as string | undefined) ?? '' })
    if (url === '/api/v1/unused-report') {
      reads += 1
      return Promise.resolve(
        json(reads > 1 && opts.secondReport ? opts.secondReport : report),
      )
    }
    if (url === '/api/v1/backup-targets') {
      return Promise.resolve(
        json(opts.targets ?? [{ id: 't1', name: 'offsite' }]),
      )
    }
    if (url.endsWith('/pin')) {
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    if (url.includes('/backups')) {
      if (method === 'GET') {
        polls += 1
        if (polls === 1 && opts.firstPoll) {
          return Promise.resolve(json({ error: 'no history' }, opts.firstPoll))
        }
      }
      const row = {
        ...record,
        status: opts.backup ?? 'succeeded',
        error: opts.backup === 'failed' ? 'disk full' : undefined,
      }
      return Promise.resolve(json(method === 'POST' ? row : [row]))
    }
    if (url.endsWith('/stop')) {
      try {
        return Promise.resolve(
          opts.stop?.() ?? json({ name: 'old-db', suspended: true }),
        )
      } catch (err) {
        return Promise.reject(err as Error)
      }
    }
    if (url.endsWith('/start')) {
      return Promise.resolve(json({ name: 'old-db' }))
    }
    return Promise.resolve(
      json({ name: 'old-db', suspended: opts.stateAfter ?? false }),
    )
  })
  return calls
}

function view() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <UnusedReportPanel />
      </QueryClientProvider>
    </AllI18n>,
  )
}

async function confirm() {
  fireEvent.click(
    await screen.findByRole('button', { name: 'Back up and stop old-db' }),
  )
  await screen.findByRole('option', { name: 'offsite' })
  fireEvent.change(screen.getByLabelText('Type old-db to confirm'), {
    target: { value: 'old-db' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Back up and stop' }))
}

const stops = (calls: { url: string }[]) =>
  calls.filter((c) => c.url.endsWith('/stop'))

describe('retire an unused database', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('lists databases when nothing else is unused', async () => {
    server({
      report: {
        databases_kept: [
          { name: 'main', uses: [{ code: 'x', detail: 'apps use it: web' }] },
        ],
      },
    })
    view()
    expect(await screen.findByText('no app uses it')).toBeInTheDocument()
    expect(screen.getByText('apps use it: web')).toBeInTheDocument()
    expect(screen.queryByText('Nothing unused right now.')).toBeNull()
  })

  it('shows the note instead of saying nothing is unused', async () => {
    server({
      report: { databases: [], databases_note: 'You cannot see every app.' },
    })
    view()
    expect(
      await screen.findByText('You cannot see every app.'),
    ).toBeInTheDocument()
    expect(screen.queryByText('Nothing unused right now.')).toBeNull()
  })

  it('backs up, pins, stops with plan and backup ids, then starts again', async () => {
    const calls = server()
    view()
    await confirm()
    expect(await screen.findByText(/old-db is stopped\./)).toBeInTheDocument()
    const pin = calls.findIndex((c) => c.url.endsWith('/b1/pin'))
    const stop = calls.findIndex((c) => c.url.endsWith('/stop'))
    expect(pin).toBeGreaterThan(-1)
    expect(stop).toBeGreaterThan(pin)
    expect(JSON.parse(calls[stop]?.body ?? '')).toEqual({
      unused_plan_id: 'p1',
      backup_id: 'b1',
    })
    fireEvent.click(screen.getByRole('button', { name: 'Start again' }))
    expect(
      await screen.findByText('old-db is starting again.'),
    ).toBeInTheDocument()
  })

  it('does not stop when the backup fails', async () => {
    const calls = server({ backup: 'failed' })
    view()
    await confirm()
    expect(await screen.findByText(/disk full/)).toBeInTheDocument()
    expect(stops(calls)).toHaveLength(0)
  })

  it('goes on after one lost read of the backup', async () => {
    const calls = server({ firstPoll: 502 })
    view()
    await confirm()
    expect(await screen.findByText(/old-db is stopped\./)).toBeInTheDocument()
    expect(stops(calls)).toHaveLength(1)
  })

  it('names the started backup when its state is refused', async () => {
    const calls = server({ firstPoll: 403 })
    view()
    await confirm()
    expect(await screen.findByText(/no history/)).toHaveTextContent(
      'Backup b1 was started.',
    )
    expect(stops(calls)).toHaveLength(0)
  })

  it('does not back up when the database changed since the plan', async () => {
    const calls = server({
      secondReport: { databases: [{ ...database, plan_id: 'p2' }] },
    })
    view()
    await confirm()
    expect(await screen.findByText(/changed since/)).toBeInTheDocument()
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0)
  })

  it('shows the reason of a 409 and keeps the backup', async () => {
    server({
      stop: () => json({ error: 'not stopped, apps use it' }, 409),
    })
    view()
    await confirm()
    expect(await screen.findByText(/apps use it/)).toHaveTextContent('b1')
    expect(screen.queryByRole('button', { name: 'Start again' })).toBeNull()
  })

  it('shows a lost answer as unclear after reading the state', async () => {
    const calls = server({
      stop: () => {
        throw new TypeError('network')
      },
      stateAfter: true,
    })
    view()
    await confirm()
    expect(await screen.findByText(/answer was lost/)).toBeInTheDocument()
    expect(screen.queryByText(/old-db is stopped\./)).toBeNull()
    expect(calls.some((c) => c.url === '/api/v1/databases/old-db')).toBe(true)
  })

  it('links to backup targets when there is none', async () => {
    server({ targets: [] })
    view()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Back up and stop old-db' }),
    )
    expect(await screen.findByText('Add a backup target')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Back up and stop' }),
    ).toBeDisabled()
  })
})
