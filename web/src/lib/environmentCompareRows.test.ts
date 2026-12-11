import { describe, expect, it } from 'vitest'
import { buildCompareRows } from './environmentCompareRows'
import type { EnvironmentCompare } from '../types/environmentCompare'

const side = (env: EnvironmentCompare['a']['env']) =>
  ({ environment: { id: 'e', name: 'e' }, env }) as EnvironmentCompare['a']

describe('buildCompareRows', () => {
  it('never offers to copy secrets or redacted values', () => {
    const rows = buildCompareRows({
      project_id: 'p',
      a: side([
        { key: 'PLAIN', value: '1', secret: false },
        { key: 'SECRET', secret: true },
        { key: 'URL', value: '•'.repeat(8), secret: false },
      ]),
      b: side([{ key: 'PLAIN', value: '2', secret: false }]),
      diff: [
        { key: 'PLAIN', secret: false, status: 'changed' },
        { key: 'SECRET', secret: true, status: 'only_in_a' },
        { key: 'URL', secret: false, status: 'only_in_a' },
      ],
      note: '',
    })
    expect(rows.map((r) => [r.key, r.canCopyToA, r.canCopyToB])).toEqual([
      ['PLAIN', true, true],
      ['SECRET', false, false],
      ['URL', false, false],
    ])
  })
})
