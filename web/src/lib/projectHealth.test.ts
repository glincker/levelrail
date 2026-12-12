import { describe, expect, it } from 'vitest'
import { projectHealth } from './projectHealth'
import type { AppListEntry } from '../types/appDetail'

function app(
  name: string,
  variant: AppListEntry['status']['variant'],
  label: string,
  project_id = 'p1',
) {
  return { name, project_id, status: { variant, label } } as AppListEntry
}

describe('projectHealth', () => {
  it('reports the worst state among the project apps only', () => {
    const health = projectHealth(
      [
        app('web', 'success', 'Healthy'),
        app('worker', 'destructive', 'Attention needed'),
        app('api', 'destructive', 'Attention needed'),
        app('other', 'destructive', 'Attention needed', 'p2'),
      ],
      'p1',
    )
    expect(health).toMatchObject({ worst: 'failing', affected: 2, total: 3 })
    expect(health?.app.name).toBe('api')
  })

  it('ranks a stopped app above a healthy one', () => {
    const health = projectHealth(
      [app('web', 'success', 'Healthy'), app('job', 'muted', 'Stopped')],
      'p1',
    )
    expect(health).toMatchObject({ worst: 'stopped', affected: 1, total: 2 })
  })

  it('is null for a project without apps', () => {
    expect(projectHealth([], 'p1')).toBeNull()
  })
})
