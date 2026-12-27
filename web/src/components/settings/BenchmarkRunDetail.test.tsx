import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BenchmarkRun } from '../../queries/benchmarks'
import { BenchmarkRunDetail } from './BenchmarkRunDetail'

const run: BenchmarkRun = {
  run: {
    id: 'r1',
    generated_at: '2026-11-01T10:00:00Z',
    version: '1.0.0',
    commit: 'abc1234',
    dirty: false,
    host_summary: 'linux',
    host_os: 'linux',
    repeat: 1,
    passed: 0,
    failed: 0,
    skipped: 0,
    created_at: '2026-11-01T10:00:00Z',
  },
  report: {
    schema_version: 1,
    generated_at: '2026-11-01T10:00:00Z',
    build: { version: '1.0.0', commit: 'abc1234', dirty: false },
    host: {
      os: 'linux',
      arch: 'amd64',
      cpus: 2,
      docker: {},
      load1_start: 0,
      load1_end: 0,
    },
    repeat: 1,
    methodology: ['Timed from the first request', 'Median of repeats'],
    caveats: [],
    results: [],
    limits: [],
  },
  groups: {},
}

describe('BenchmarkRunDetail', () => {
  it('opens the method from a button that counts its points', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(<BenchmarkRunDetail run={run} />)
    await user.click(
      screen.getByRole('button', {
        name: 'Show how these numbers were taken (2)',
      }),
    )
    expect(await screen.findByText('Median of repeats')).toBeInTheDocument()
  })
})
