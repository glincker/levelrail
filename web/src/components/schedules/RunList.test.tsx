import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ScheduleEntry } from '@/queries/schedules'
import { AllI18n } from '../../test/allI18n'
import { RunList } from './RunList'
import { findRuns, runsOnDay } from './runs'

const task = (target: string, runPath?: string): ScheduleEntry => ({
  kind: 'task',
  resource_type: 'app',
  targets: [target],
  at: '2026-03-02T06:00:00Z',
  ...(runPath ? { run_path: runPath } : {}),
})

describe('RunList', () => {
  it('offers Run now only on rows the viewer may run', () => {
    const runs = runsOnDay(
      findRuns([
        task('web', '/api/v1/apps/web/scheduled-tasks/st_1/run'),
        task('api'),
      ]),
      '2026-03-02',
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <RunList runs={runs} />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(
      screen.getByRole('button', { name: 'Run the Job of web now' }),
    ).toBeTruthy()
    expect(screen.getAllByRole('button')).toHaveLength(1)
  })
})
