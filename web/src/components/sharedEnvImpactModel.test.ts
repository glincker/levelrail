import { describe, expect, it } from 'vitest'
import { diffSharedEnv, sharedEnvLayers } from './sharedEnvImpactModel'

const vars = new Map([
  [
    'project:p',
    [
      { key: 'A', value: '1', secret: false },
      { key: 'OWN', value: 'x', secret: false },
    ],
  ],
  [
    'environment:dev',
    [
      { key: 'A', value: '2', secret: false },
      { key: 'TOKEN', value: '', secret: true },
      { key: 'GONE', value: 'g', secret: false },
    ],
  ],
  [
    'environment:prod',
    [
      { key: 'TOKEN', value: '', secret: true },
      { key: 'NEW', value: 'n', secret: false },
    ],
  ],
])

describe('diffSharedEnv', () => {
  it('reports added, removed and changed names, skipping the app own keys', () => {
    const diff = diffSharedEnv(
      sharedEnvLayers({ projectId: 'p', environmentId: 'dev' }),
      sharedEnvLayers({ projectId: 'p', environmentId: 'prod' }),
      vars,
      ['OWN'],
    )
    expect(diff).toEqual({
      added: ['NEW'],
      removed: ['GONE'],
      changed: ['A', 'TOKEN'],
    })
  })

  it('drops the organization layer without a project', () => {
    expect(sharedEnvLayers({ orgId: 'o', environmentId: 'e' })).toEqual([
      { scope: 'environment', id: 'e' },
    ])
  })
})
