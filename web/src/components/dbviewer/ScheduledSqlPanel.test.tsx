import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import {
  mayHaveStarted,
  type SqlRun,
  type SqlSchedule,
} from '../../queries/sqlSchedules'
import { AllI18n } from '../../test/allI18n'
import { DatabaseConsolePanel } from './DatabaseConsolePanel'
import { ScheduledSqlPanel } from './ScheduledSqlPanel'
import { ScheduleSqlDialog } from './ScheduleSqlDialog'

const auth = vi.hoisted(() => ({ root: true, engine: 'postgres' }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => auth.root }))
vi.mock('../../queries/databases', async (original) => ({
  ...(await original<typeof import('../../queries/databases')>()),
  useDatabase: () => ({ data: { name: 'main', engine: auth.engine } }),
}))
vi.mock('./ExplorerStatusStrip', () => ({ ExplorerStatusStrip: () => null }))
vi.mock('./ConsoleSidebar', () => ({ ConsoleSidebar: () => null }))
vi.mock('./SqlEditor', () => ({ SqlEditor: () => null }))

const BASE = '/api/v1/databases/main/sql-schedules'

const lastRun = (status: SqlRun['status']): SqlRun => ({
  id: 'r1',
  due_at: '2026-03-02T03:00:00Z',
  started_at: '2026-03-02T03:00:00Z',
  status,
  duration_ms: 12,
  row_count: 1,
  first_rows: { columns: ['total'], rows: [['42']] },
})

const schedule = (over: Partial<SqlSchedule> = {}): SqlSchedule => ({
  id: 's1',
  name: 'old sessions',
  sql: 'delete from sessions',
  writes: true,
  cron: '0 3 * * *',
  timezone: 'UTC',
  enabled: true,
  next_run_at: '2026-03-03T03:00:00Z',
  created_at: '2026-03-01T00:00:00Z',
  last_run: lastRun('succeeded'),
  ...over,
})

let list: SqlSchedule[]
let sent: { line: string; body: string }[]
let answer: () => Promise<Response>

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

function show(ui: ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <AllI18n>{ui}</AllI18n>
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

beforeEach(() => {
  auth.root = true
  auth.engine = 'postgres'
  sessionStorage.clear()
  localStorage.clear()
  list = [schedule()]
  sent = []
  answer = () => Promise.resolve(json({ ...lastRun('running'), id: 'r2' }, 202))
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : input.toString()
      const method = init?.method ?? 'GET'
      if (method !== 'GET') {
        sent.push({
          line: `${method} ${url}`,
          body: (init?.body as string | undefined) ?? '',
        })
        return answer()
      }
      if (url.includes('/runs')) {
        return Promise.resolve(
          json(list[0]?.last_run ? [list[0].last_run] : []),
        )
      }
      return Promise.resolve(json(url.includes('/sql-schedules') ? list : []))
    }),
  )
})

const panel = <ScheduledSqlPanel databaseName="main" canScheduleWrites />

describe('ScheduledSqlPanel', () => {
  it('runs a change only after the database name is typed, each time', async () => {
    const user = show(panel)
    await user.click(await screen.findByRole('button', { name: 'Run now' }))
    const confirm = () => screen.getByRole('button', { name: 'Run now' })
    expect(confirm()).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'main')
    await user.click(confirm())
    await waitFor(() => {
      expect(sent).toEqual([
        { line: `POST ${BASE}/s1/run`, body: '{"confirm":"main"}' },
      ])
    })
    await waitFor(() => {
      expect(screen.queryByRole('textbox')).toBeNull()
    })
    await user.click(await screen.findByRole('button', { name: 'Run now' }))
    expect(screen.getByRole('textbox')).toHaveValue('')
  })

  it('sends a run once when no answer comes back and reads the runs instead', async () => {
    list = [schedule({ writes: false, sql: 'select 1' })]
    answer = () => Promise.reject(new TypeError('Failed to fetch'))
    const user = show(panel)
    await user.click(await screen.findByRole('button', { name: 'Run now' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'may have started',
    )
    expect(sent).toHaveLength(1)
    expect(await screen.findByRole('list', { name: 'Runs' })).toBeVisible()
  })

  it('asks to check the data after an unclear change and offers no run', async () => {
    list = [
      schedule({
        enabled: false,
        paused_reason: 'the last run may or may not have changed data',
        last_run: lastRun('unknown'),
      }),
    ]
    const user = show(panel)
    expect(await screen.findByText(/Check the data, then resume/)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Run now' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Resume' }))
    expect(sent).toHaveLength(0)
    await user.click(
      screen.getByRole('button', { name: 'I checked the data, resume' }),
    )
    await waitFor(() => {
      expect(sent.map((s) => s.line)).toEqual([`POST ${BASE}/s1/resume`])
    })
  })

  it('shows the first rows of a run on request', async () => {
    // jsdom has no layout, so the virtualized grid would render no rows.
    for (const size of ['clientHeight', 'clientWidth'] as const) {
      vi.spyOn(Element.prototype, size, 'get').mockReturnValue(240)
    }
    const user = show(panel)
    await user.click(await screen.findByRole('button', { name: 'Runs' }))
    await user.click(
      await screen.findByRole('button', { name: 'Show first rows' }),
    )
    expect(await screen.findByText('42')).toBeVisible()
    vi.restoreAllMocks()
  })

  it('says why the last run failed without opening the history', async () => {
    list = [
      schedule({
        last_run: { ...lastRun('failed'), reason: 'statement timed out' },
      }),
    ]
    show(panel)
    expect(await screen.findByText('statement timed out')).toBeVisible()
  })

  it('offers no run or edit of a change to someone without write access', async () => {
    auth.root = false
    show(panel)
    expect(await screen.findByRole('button', { name: 'Pause' })).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Run now' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })
})

it.each([
  [400, false],
  [408, true],
  [500, true],
  [501, false],
  [503, false],
  [524, true],
])('knows whether a run may have started after %i', (status, want) => {
  expect(mayHaveStarted(new ApiError(status, 'x'))).toBe(want)
})

describe('ScheduleSqlDialog', () => {
  const dialog = (sql: string, writes: boolean, edit?: SqlSchedule) => (
    <ScheduleSqlDialog
      databaseName="main"
      open
      onOpenChange={() => undefined}
      sql={sql}
      schedule={edit}
      canScheduleWrites={writes}
    />
  )

  it('schedules a change through the write route with the typed name', async () => {
    answer = () => Promise.resolve(json(schedule(), 201))
    const user = show(dialog('delete from sessions', true))
    await user.type(screen.getByLabelText('Name'), 'cleanup')
    const submit = screen.getByRole('button', { name: 'Schedule' })
    expect(submit).toBeDisabled()
    await user.type(
      screen.getByLabelText('Type main to schedule a change'),
      'main',
    )
    await user.click(submit)
    await waitFor(() => {
      expect(sent).toHaveLength(1)
    })
    expect(sent[0]?.line).toBe(`POST ${BASE}/write`)
    expect(JSON.parse(sent[0]?.body ?? '')).toMatchObject({
      name: 'cleanup',
      sql: 'delete from sessions',
      confirm: 'main',
    })
  })

  it('refuses a change on an engine that only schedules reads', async () => {
    const user = show(dialog('delete from sessions', false))
    await user.type(screen.getByLabelText('Name'), 'cleanup')
    expect(screen.getByRole('alert')).toHaveTextContent('only schedule')
    expect(screen.getByRole('button', { name: 'Schedule' })).toBeDisabled()
  })

  it('never sends the statement when it edits a schedule', async () => {
    answer = () => Promise.resolve(json(schedule()))
    const user = show(dialog('delete from sessions', true, schedule()))
    await user.click(screen.getByRole('button', { name: 'Every hour' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(sent).toHaveLength(1)
    })
    expect(sent[0]?.line).toBe(`PATCH ${BASE}/s1`)
    expect(JSON.parse(sent[0]?.body ?? '')).toEqual({
      name: 'old sessions',
      cron: '0 * * * *',
      timezone: 'UTC',
    })
  })
})

describe('DatabaseConsolePanel', () => {
  it.each([
    ['mysql', true],
    ['clickhouse', true],
    ['redis', false],
    ['mongodb', false],
  ])('shows scheduled SQL for %s: %s', async (engine, shown) => {
    auth.engine = engine
    show(<DatabaseConsolePanel databaseName="main" />)
    const heading = { name: 'Scheduled' }
    if (shown) {
      expect(await screen.findByRole('heading', heading)).toBeVisible()
    } else {
      expect(screen.queryByRole('heading', heading)).toBeNull()
    }
  })
})
