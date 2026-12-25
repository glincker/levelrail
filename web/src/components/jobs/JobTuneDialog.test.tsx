import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import JobTuneDialog from './JobTuneDialog'

const row = {
  app: 'web',
  job_id: 'j1',
  name: 'report',
  runs: 10,
  median_ms: 1000,
  p95_ms: 1000,
  longest_ms: 1000,
  overlaps: 0,
  timeouts: 1,
  memory_kills: 0,
  effective_timeout_seconds: 600,
  finding: 'timeout_too_short',
  change: { field: 'timeout_seconds', from: '600', to: '780' },
  plan_hash: 'h1',
}

afterEach(() => vi.unstubAllGlobals())

describe('JobTuneDialog', () => {
  it('sends the shown change without starting a run', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            init?.method === 'POST'
              ? {
                  applied: 0,
                  results: [
                    {
                      ...row.change,
                      app: 'web',
                      job_id: 'j1',
                      status: 'changed',
                    },
                  ],
                }
              : { min_runs: 10, jobs: [row] },
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <JobTuneDialog app="web" onClose={() => {}} />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(screen.getByRole('status')).toBeTruthy())
    const sent = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(JSON.parse(sent?.[1]?.body as string)).toEqual({
      items: [{ app: 'web', job_id: 'j1', ...row.change, plan_hash: 'h1' }],
      run: false,
    })
  })
})
