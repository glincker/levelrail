import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ScheduleEntry, ScheduleOverview } from '@/queries/schedules'
import { AllI18n } from '../../test/allI18n'
import { editRoute, findRuns, runsOnDay } from './runs'
import { SchedulesTimeline } from './SchedulesTimeline'

vi.mock('@/lib/userPreferences', () => ({ getUserTimezone: () => 'UTC' }))

const entry = (
  kind: ScheduleEntry['kind'],
  at: string,
  target: string,
  extra: Partial<ScheduleEntry> = {},
): ScheduleEntry => ({
  kind,
  resource_type: 'app',
  targets: [target],
  at,
  ...extra,
})

const items = [
  entry('backup', '2026-03-02T06:00:00Z', 'web'),
  entry('restart', '2026-03-02T06:05:00Z', 'web'),
  entry('task', '2026-03-02T18:00:00Z', 'api'),
  entry('deploy', '2026-03-03T12:00:00Z', 'api'),
]

const data: ScheduleOverview = {
  from: '2026-03-02T00:00:00Z',
  to: '2026-03-04T00:00:00Z',
  days: 2,
  items,
  truncated: false,
}

describe('day strip', () => {
  it('marks only different schedules that meet on one target', () => {
    const runs = findRuns(
      [...items, entry('backup', '2026-03-02T18:00:00Z', 'db')],
      15,
    )
    expect(
      runs.filter((r) => r.clashes.length).map((r) => r.entry.kind),
    ).toEqual(['backup', 'restart'])
    const repeat = [
      entry('task', '2026-03-02T06:00:00Z', 'web'),
      entry('task', '2026-03-02T06:05:00Z', 'web'),
    ]
    expect(findRuns(repeat, 15).every((r) => !r.clashes.length)).toBe(true)
  })

  it('links scheduled SQL to the console of its database', () => {
    const sql = entry('sql', '2026-03-02T06:00:00Z', 'main', {
      resource_type: 'database',
    })
    expect(editRoute(sql)).toBe('/databases/$name/console')
  })

  it('splits a window over midnight across both days', () => {
    const runs = findRuns([
      entry('maintenance', '2026-03-02T23:00:00Z', 'web', {
        ends_at: '2026-03-03T01:00:00Z',
      }),
    ])
    expect(runsOnDay(runs, '2026-03-02')[0]).toMatchObject({
      from: 1380,
      to: 1440,
    })
    expect(runsOnDay(runs, '2026-03-03')[0]).toMatchObject({ from: 0, to: 60 })
  })

  it('places runs by time and keeps the list in step with the day', () => {
    const { container } = render(
      <AllI18n>
        <SchedulesTimeline data={data} />
      </AllI18n>,
    )
    const marks = [...container.querySelectorAll('rect')]
    expect(marks.map((m) => m.getAttribute('x')).sort()).toContain('25%')
    expect(container.querySelectorAll('rect[data-clash]')).toHaveLength(2)
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
    expect(screen.getByText('Clashes with Restart web')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: /Tue/ }))
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(screen.getByText('12:00')).toBeTruthy()
  })
})
