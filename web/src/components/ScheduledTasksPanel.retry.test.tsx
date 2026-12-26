import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import jobsEn from '../locales/en/jobs.json'
import { JobRunsPanel } from './JobRunsPanel'
import { ScheduledTasksPanel } from './ScheduledTasksPanel'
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

// Fails path until recover() is called: the lazy Spark panel reads the same job
// list, so a fail-once stub lets its mount refetch clear the error on its own.
function failUntilRecovered(path: string) {
  let failing = true
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = new URL(
        input instanceof Request ? input.url : input,
        'http://localhost',
      )
      if (url.pathname !== path) {
        return Promise.resolve(response(404, { error: 'not stubbed' }))
      }
      return Promise.resolve(
        failing ? response(500, { error: 'boom' }) : response(200, []),
      )
    }),
  )
  return () => {
    failing = false
  }
}

describe('job load errors', () => {
  // Load the lazy panel up front so it does not mount midway through a test.
  beforeAll(async () => {
    await import('./SparkJobsPanel')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('retries the run history', async () => {
    const recover = failUntilRecovered('/api/v1/apps/demo-app/job-runs')
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobRunsPanel appName="demo-app" />
      </QueryClientProvider>,
    )

    const retry = await screen.findByRole('button', { name: 'Retry' })
    recover()
    await user.click(retry)
    expect(
      await screen.findByText(jobsEn.history.emptyTitle),
    ).toBeInTheDocument()
  })

  it('retries the job list', async () => {
    const recover = failUntilRecovered('/api/v1/apps/demo-app/jobs')
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <ScheduledTasksPanel appName="demo-app" />
      </QueryClientProvider>,
    )

    // The panel's own Retry comes first; the lazy Spark section reads the same list.
    const [retry] = await screen.findAllByRole('button', { name: 'Retry' })
    recover()
    await user.click(retry!)
    expect(await screen.findByText(jobsEn.empty.title)).toBeInTheDocument()
  })
})
