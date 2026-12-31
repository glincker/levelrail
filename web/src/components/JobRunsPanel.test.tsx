import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import wireJobsEn from '../locales/en/wireJobs.json'
import { JobRunsPanel } from './JobRunsPanel'
import type { JobRun, ScheduledTask } from '../types/scheduledTasks'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn, wireJobs: wireJobsEn } },
  interpolation: { escapeValue: false },
})

function run(over: Partial<JobRun>): JobRun {
  return {
    id: 'jr_1',
    task_id: 'sct_1',
    job_name: 'nightly',
    service_name: 'demo-app',
    trigger: 'schedule',
    status: 'success',
    started_at: '2026-08-15T03:00:00Z',
    duration_ms: 1500,
    attempts: 1,
    ...over,
  }
}

function jsonResponse(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderPanel() {
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <JobRunsPanel appName="demo-app" />
    </QueryClientProvider>,
  )
}

describe('JobRunsPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('lists runs with status, trigger and exit code and draws the duration trend', async () => {
    const runs = [
      run({ id: 'jr_3', status: 'failed', exit_code: 2, trigger: 'manual' }),
      run({ id: 'jr_2', started_at: '2026-08-14T03:00:00Z', duration_ms: 900 }),
      run({ id: 'jr_1', started_at: '2026-08-13T03:00:00Z' }),
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse(runs))),
    )

    renderPanel()

    expect(await screen.findByText('Failed')).toBeInTheDocument()
    expect(screen.getByText('Manual')).toBeInTheDocument()
    expect(screen.getAllByText('nightly')).toHaveLength(3)
    expect(
      screen.getByRole('img', { name: /last 3 finished runs/i }),
    ).toBeInTheDocument()
  })

  it('stops a running run after a confirm step', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      void input
      void init
      return Promise.resolve(
        jsonResponse([
          run({ id: 'jr_2', status: 'running' }),
          run({ id: 'jr_1' }),
        ]),
      )
    })
    vi.stubGlobal('fetch', fetchMock)

    renderPanel()

    const stops = await screen.findAllByRole('button', { name: 'Stop' })
    expect(stops).toHaveLength(1)
    await user.click(stops[0]!)
    await user.click(screen.getByRole('button', { name: 'Stop run' }))
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([url, init]) =>
            url === '/api/v1/apps/demo-app/jobs/sct_1/runs/jr_2/cancel' &&
            init?.method === 'POST',
        ),
      ).toBe(true)
    })
  })

  it('asks the server for the chosen status', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      void input
      return Promise.resolve(jsonResponse([]))
    })
    vi.stubGlobal('fetch', fetchMock)

    renderPanel()
    await screen.findByText(/no runs yet/i)

    await user.click(screen.getByRole('combobox', { name: /status/i }))
    await user.click(await screen.findByRole('option', { name: 'Failed' }))

    await waitFor(() => {
      const urls = fetchMock.mock.calls.map(([input]) => input as string)
      expect(urls.some((u) => u.includes('status=failed'))).toBe(true)
    })
  })
})

describe('JobRunsPanel re-run', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  async function rerun(command: string[], edit?: [string, string]) {
    const user = userEvent.setup()
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input as string
      if (init?.method === 'POST') return Promise.resolve(jsonResponse({}))
      if (url.endsWith('/jobs')) {
        return Promise.resolve(jsonResponse([{ id: 'sct_1', command }]))
      }
      return Promise.resolve(jsonResponse([run({})]))
    })
    vi.stubGlobal('fetch', fetchMock)

    renderPanel()
    await user.click(
      await screen.findByRole('button', {
        name: jobsEn.history.rerun,
      }),
    )
    const input = await screen.findByLabelText(jobsEn.history.rerunCommand)
    await waitFor(() => expect(input).not.toHaveValue(''))
    const shown = (input as HTMLInputElement).value
    if (edit) {
      await user.clear(input)
      await user.type(input, edit[1])
      expect(shown).toBe(edit[0])
    }
    await user.click(
      screen.getByRole('button', { name: jobsEn.history.rerunSubmit }),
    )
    const post = await waitFor(() => {
      const call = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(call).toBeDefined()
      return call
    })
    const body = post?.[1]?.body
    return typeof body === 'string'
      ? (JSON.parse(body) as { command?: string[] }).command
      : undefined
  }

  it('keeps an edited shell script as one sh -c argument', async () => {
    const sent = await rerun(
      ['sh', '-c', 'echo one && echo two'],
      ['echo one && echo two', 'echo one && echo three'],
    )
    expect(sent).toEqual(['sh', '-c', 'echo one && echo three'])
  })

  it('sends no command when unchanged', async () => {
    expect(await rerun(['sh', '-c', 'echo a && echo b'])).toBeUndefined()
  })

  it('splits any other argv on spaces as before', async () => {
    const sent = await rerun(['echo', 'a'], ['echo a', 'echo b'])
    expect(sent).toEqual(['echo', 'b'])
  })
})

describe('JobRunsPanel re-run variables', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends the variables typed for this run', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      void input
      void init
      return Promise.resolve(jsonResponse([run({ id: 'jr_1' })]))
    })
    vi.stubGlobal('fetch', fetchMock)

    renderPanel()

    await user.click(
      await screen.findByRole('button', { name: 'Re-run with changes' }),
    )
    await user.click(screen.getByRole('button', { name: 'Add variable' }))
    await user.type(screen.getByRole('textbox', { name: 'Name 1' }), 'MODE')
    await user.type(screen.getByRole('textbox', { name: 'Value 1' }), 'dry')
    await user.click(screen.getByRole('button', { name: 'Add variable' }))
    expect(screen.getByRole('textbox', { name: 'Name 2' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Remove 2' }))
    expect(screen.queryByRole('textbox', { name: 'Name 2' })).toBeNull()
    await user.type(
      screen.getByRole('textbox', { name: 'Command' }),
      'backup --dry',
    )
    await user.click(screen.getByRole('button', { name: 'Re-run' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) =>
        (url as string).endsWith('/runs/jr_1/rerun'),
      )
      expect(call?.[1]?.body).toContain('"env":{"MODE":"dry"}')
    })
  })
})

describe('JobRunsPanel empty state', () => {
  afterEach(() => vi.unstubAllGlobals())

  const task: ScheduledTask = {
    id: 'sct_1',
    name: 'nightly',
    command: ['true'],
    schedule: '0 3 * * *',
    enabled: true,
    consecutive_failures: 0,
  } as ScheduledTask

  it.each([
    ['sct_1', 1],
    ['', 0],
  ])('offers Run now for selected job %j: %i', async (jobId, count) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse([]))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobRunsPanel
          appName="demo-app"
          jobs={[{ id: 'sct_1', label: 'nightly', task }]}
          jobId={jobId}
        />
      </QueryClientProvider>,
    )
    await screen.findByText('No runs yet. Use Run now to start one.')
    expect(screen.queryAllByRole('button', { name: 'Run now' })).toHaveLength(
      count,
    )
  })
})
