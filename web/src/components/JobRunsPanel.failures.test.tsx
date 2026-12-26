import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { JobRunsPanel } from './JobRunsPanel'

afterEach(() => vi.unstubAllGlobals())

const run = (id: string, job: string, status: string) => ({
  id,
  task_id: 'sct_1',
  job_name: job,
  service_name: 'web',
  trigger: 'schedule',
  status,
  started_at: '2026-08-15T03:00:00Z',
  duration_ms: 1500,
  attempts: 1,
})

describe('JobRunsPanel any failure filter', () => {
  it('keeps failed and timed out runs and drops the successful ones', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(
        new Response(
          JSON.stringify([
            run('r1', 'good-job', 'success'),
            run('r2', 'broken-job', 'failed'),
            run('r3', 'slow-job', 'timeout'),
          ]),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <JobRunsPanel appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect((await screen.findAllByText('good-job')).length).toBeGreaterThan(0)

    const user = userEvent.setup()
    await user.click(screen.getByRole('combobox', { name: 'Status' }))
    await user.click(await screen.findByRole('option', { name: 'Any failure' }))

    expect(screen.queryByText('good-job')).not.toBeInTheDocument()
    expect(screen.getAllByText('broken-job').length).toBeGreaterThan(0)
    expect(screen.getAllByText('slow-job').length).toBeGreaterThan(0)
    for (const [url] of fetchMock.mock.calls) {
      expect(url).not.toContain('status=')
    }
  })
})
