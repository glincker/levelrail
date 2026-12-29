import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import jobsEn from '../locales/en/jobs.json'
import { JobRunsPanel } from './JobRunsPanel'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['jobs'],
  defaultNS: 'jobs',
  resources: { en: { jobs: jobsEn } },
  interpolation: { escapeValue: false },
})

const runs = Array.from({ length: 50 }, (_, i) => ({
  id: `jr_${i}`,
  task_id: 'sct_1',
  job_name: 'nightly',
  service_name: 'demo-app',
  trigger: 'schedule',
  status: 'success',
  started_at: '2026-08-15T03:00:00Z',
  duration_ms: 10,
  attempts: 1,
}))

describe('JobRunsPanel history', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('reads one job and asks for more when the page is full', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(runs),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <JobRunsPanel
          appName="demo-app"
          jobs={[{ id: 'sct_1', label: 'nightly' }]}
          jobId="sct_1"
        />
      </QueryClientProvider>,
    )

    await userEvent.click(
      await screen.findByRole('button', { name: 'Show older runs' }),
    )

    await waitFor(() => {
      expect(fetchMock).toHaveBeenLastCalledWith(
        '/api/v1/apps/demo-app/jobs/sct_1/runs?limit=100',
        { signal: expect.any(AbortSignal) as AbortSignal },
      )
    })
  })
})
