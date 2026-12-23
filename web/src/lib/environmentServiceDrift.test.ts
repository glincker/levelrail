import { describe, expect, it } from 'vitest'
import type { AppListEntry } from '../types/appDetail'
import { computeServiceDrift, serviceKey } from './environmentServiceDrift'

function app(
  name: string,
  image: string,
  replicas: number,
  env: string[],
): AppListEntry {
  return {
    name,
    image,
    replicas,
    env: Object.fromEntries(env.map((k) => [k, 'x'])),
  } as unknown as AppListEntry
}

describe('computeServiceDrift', () => {
  it('pairs by name minus environment and flags image, replicas and env keys', () => {
    const rows = computeServiceDrift(
      [
        app('web-staging', 'web:2', 1, ['A', 'B']),
        app('db-staging', 'pg:1', 1, []),
      ],
      'staging',
      [
        app('web-prod', 'web:1', 3, ['A', 'C']),
        app('cache-prod', 'r:1', 1, []),
      ],
      'prod',
    )
    const web = rows.find((r) => r.key === 'web')
    expect(web).toMatchObject({
      image: true,
      replicas: true,
      envOnlyA: ['B'],
      envOnlyB: ['C'],
      drifted: true,
    })
    expect(rows.find((r) => r.key === 'db')?.b).toBeUndefined()
    expect(rows.find((r) => r.key === 'cache')?.a).toBeUndefined()
  })

  it('reports in sync when nothing differs', () => {
    const [row] = computeServiceDrift(
      [app('web-a', 'w:1', 2, ['K'])],
      'a',
      [app('web-b', 'w:1', 2, ['K'])],
      'b',
    )
    expect(row?.drifted).toBe(false)
    expect(serviceKey('prod-api', 'prod')).toBe('api')
  })
})
