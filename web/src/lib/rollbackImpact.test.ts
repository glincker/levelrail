import { describe, expect, it } from 'vitest'
import { rollbackImpact } from './rollbackImpact'
import type { DeployCompare } from '../types/deployCompare'

function compare(over: Partial<DeployCompare> = {}): DeployCompare {
  return {
    service_name: 'web',
    from: {
      deploy_id: 'dep_0',
      is_current: false,
      image: 'web:1',
      port: 3000,
      env: [{ key: 'A', kind: 'literal', value: '1' }],
    },
    to: { is_current: true, image: 'web:2', port: 3000 },
    changes: [],
    unsnapshotted_fields: [],
    note: '',
    ...over,
  }
}

describe('rollbackImpact', () => {
  it('reports the image going from the live release back to the target', () => {
    const r = rollbackImpact(
      compare({ changes: [{ field: 'image', from: 'web:1', to: 'web:2' }] }),
    )
    expect(r.image).toEqual({ now: 'web:2', after: 'web:1' })
  })

  it('reads env changes from the target view: added keys are dropped, removed ones restored', () => {
    const r = rollbackImpact(
      compare({
        env_changes: [
          { key: 'NEW_KEY', kind: 'literal', status: 'added' },
          { key: 'OLD_KEY', kind: 'literal', status: 'removed' },
          {
            key: 'MODE',
            kind: 'literal',
            status: 'changed',
            from: 'a',
            to: 'b',
          },
        ],
      }),
    )
    expect(r.envDropped).toEqual(['NEW_KEY'])
    expect(r.envRestored).toEqual(['OLD_KEY'])
    expect(r.envReverted).toEqual(['MODE'])
  })

  it('never claims a change for secret or database keys', () => {
    const r = rollbackImpact(
      compare({
        env_changes: [
          { key: 'TOKEN', kind: 'secret', status: 'added' },
          { key: 'DB', kind: 'database', status: 'removed' },
        ],
      }),
    )
    expect(r.envDropped).toEqual([])
    expect(r.envRestored).toEqual([])
    expect(r.envReverted).toEqual([])
  })

  it('splits config fields into restored and kept, newest value first', () => {
    const r = rollbackImpact(
      compare({
        changes: [
          { field: 'replicas', from: '1', to: '3' },
          { field: 'domains', from: 'a.test', to: 'b.test' },
          { field: 'volumes', from: '', to: 'data' },
          { field: 'commit_sha', from: 'a', to: 'b' },
        ],
      }),
    )
    expect(r.restored).toEqual([{ field: 'replicas', now: '3', after: '1' }])
    expect(r.keptFields).toEqual(['domains', 'volumes'])
  })

  it('says config is not restored when the target recorded no snapshot', () => {
    const r = rollbackImpact(
      compare({
        from: { deploy_id: 'dep_0', is_current: false, image: 'web:1' },
        changes: [{ field: 'replicas', from: '', to: '3' }],
        env_changes: [{ key: 'X', kind: 'literal', status: 'added' }],
      }),
    )
    expect(r.configRestored).toBe(false)
    expect(r.restored).toEqual([])
    expect(r.envDropped).toEqual([])
  })
})
