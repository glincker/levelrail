import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import jobsEn from '../locales/en/jobs.json'
import { RunLogsDialog } from './JobRunsPanel'
import type { JobRun } from '../types/scheduledTasks'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs', 'common'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function response(status: number, body: unknown): Response {
  return {
    ok: status < 400,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

const run: JobRun = {
  id: 'jr_1',
  task_id: 'sct_1',
  job_name: 'nightly',
  service_name: 'demo-app',
  trigger: 'schedule',
  status: 'success',
  started_at: '2026-08-15T03:00:00Z',
  duration_ms: 1500,
  attempts: 1,
}

async function openLogs() {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <RunLogsDialog appName="demo-app" run={run} />
    </QueryClientProvider>,
  )
  await user.click(screen.getByRole('button', { name: /logs/i }))
  return user
}

describe('RunLogsDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows a failed load with Retry, never the empty text', async () => {
    let fail = true
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          fail
            ? response(500, { error: 'boom' })
            : response(200, { ...run, output: 'all done' }),
        ),
      ),
    )
    const user = await openLogs()

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
    expect(screen.queryByText(jobsEn.history.logsEmpty)).not.toBeInTheDocument()

    fail = false
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('all done')).toBeInTheDocument()
  })

  it('keeps the empty text for a run without output', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(response(200, run))),
    )
    await openLogs()

    expect(
      await screen.findByText(jobsEn.history.logsEmpty),
    ).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
