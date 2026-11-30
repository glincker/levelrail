import { describe, expect, it } from 'vitest'
import { deployDiff, envValueVisible } from './deployDiff'
import type { DeployCompare } from '../types/deployCompare'

const side = { is_current: false, image: 'a' }
const base: DeployCompare = {
  service_name: 'web',
  from: side,
  to: side,
  changes: [
    { field: 'image', from: 'a:1', to: 'a:2' },
    { field: 'commit_sha', from: 'abc', to: 'def' },
    { field: 'replicas', from: '1', to: '2' },
  ],
  env_changes: [
    { key: 'A', kind: 'literal', status: 'added', to: '1' },
    { key: 'S', kind: 'secret', status: 'changed' },
  ],
  unsnapshotted_fields: [],
  note: '',
}

describe('deployDiff', () => {
  it('groups image, config and env', () => {
    const d = deployDiff(base)
    expect(d.image.map((c) => c.field)).toEqual(['image', 'commit_sha'])
    expect(d.config.map((c) => c.field)).toEqual(['replicas'])
    expect(d.env).toHaveLength(2)
    expect(d.total).toBe(5)
  })

  it('shows values for literal keys only', () => {
    const mk = (kind: 'literal' | 'secret' | 'database' | 'vault') => ({
      key: 'K',
      kind,
      status: 'changed' as const,
    })
    expect(envValueVisible(mk('literal'))).toBe(true)
    expect(envValueVisible(mk('secret'))).toBe(false)
    expect(envValueVisible(mk('database'))).toBe(false)
    expect(envValueVisible(mk('vault'))).toBe(false)
  })
})
