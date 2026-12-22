import { describe, expect, it } from 'vitest'
import type { CoverageRow } from '../../../types/backupCoverage'
import { backupCounts, overviewRisks, projectCoverage } from './overviewModel'

const row = (over: Partial<CoverageRow>) =>
  ({
    kind: 'volume',
    name: 'data',
    state: 'unprotected',
    ...over,
  }) as CoverageRow

describe('overview model', () => {
  const rows = [
    row({ app_name: 'web' }),
    row({ app_name: 'other' }),
    row({ app_name: 'web', name: 'cache', scratch: true }),
    row({ kind: 'database', name: 'orders', state: 'verified' }),
  ]
  const workloads = [
    { kind: 'app' as const, name: 'web', nodeId: '' },
    { kind: 'database' as const, name: 'orders', nodeId: '' },
  ]

  it('keeps only this project and skips scratch volumes', () => {
    const mine = projectCoverage(rows, workloads)
    expect(mine.map((r) => r.name)).toEqual(['data', 'orders'])
    expect(backupCounts(mine)).toMatchObject({ verified: 1, missing: 1 })
  })

  it('replaces a generic app risk with its failed deploy', () => {
    const risks = overviewRisks(
      [{ key: 'down:app:web', id: 'workload', name: 'web' }],
      projectCoverage(rows, workloads),
      ['web'],
      [],
    )
    expect(risks.map((r) => r.id)).toEqual(['deployFailed', 'volumeNoBackups'])
  })
})
