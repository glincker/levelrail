import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import { JobDialog } from './JobDialog'
import { copyName } from '../lib/jobCopy'
import type { ScheduledTask } from '../types/scheduledTasks'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

const SOURCE: ScheduledTask = {
  id: 'task_1',
  service_name: 'demo-app',
  name: 'nightly',
  mode: 'exec',
  command: ['/bin/report', '--full run'],
  schedule: '0 3 * * *',
  enabled: true,
  concurrency_policy: 'forbid',
  keep_runs: 7,
  consecutive_failures: 0,
  created_at: '2026-01-01T00:00:00.000000000Z',
  updated_at: '2026-01-01T00:00:00.000000000Z',
}

describe('duplicate job', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('picks a name no other job uses', () => {
    expect(copyName('nightly', ['nightly', 'nightly-copy'])).toBe(
      'nightly-copy-2',
    )
    expect(copyName('a'.repeat(63), [])).toHaveLength(63)
    expect(copyName(undefined, [])).toBe('')
  })

  it('creates a disabled copy that keeps the stored command', async () => {
    const user = userEvent.setup()
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === 'POST') {
          bodies.push(JSON.parse(init.body as string))
        }
        return Promise.resolve(
          new Response(JSON.stringify(init?.method ? SOURCE : []), {
            status: init?.method ? 201 : 200,
          }),
        )
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobDialog appName="demo-app" duplicateOf={SOURCE} jobs={[SOURCE]} />
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button', { name: 'Duplicate' }))
    await user.click(screen.getByRole('button', { name: 'Create job' }))

    await waitFor(() => expect(bodies).toHaveLength(1))
    expect(bodies[0]).toMatchObject({
      name: 'nightly-copy',
      enabled: false,
      command: SOURCE.command,
      keep_runs: 7,
    })
  })
})
