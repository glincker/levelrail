import { describe, expect, it } from 'vitest'
import { annotateDeployMarkers } from './deployDelta'
import type { ChartMarker } from './metricChart'

const marker: ChartMarker = {
  key: 'd',
  t: 300_000,
  color: 'c',
  tooltip: 'Deploy',
  kind: 'deploy',
}
const rows = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9].map((i) => ({
  t: i * 60_000,
  primary: i < 5 ? 10 : 30,
}))

describe('annotateDeployMarkers', () => {
  it('reports the change across the deploy', () => {
    const [got] = annotateDeployMarkers([marker], rows, 600_000, (d) =>
      String(d.change),
    )
    expect(got?.tooltip).toBe('Deploy. 200')
  })
  it('stays quiet with too few readings', () => {
    const [got] = annotateDeployMarkers(
      [marker],
      rows.slice(0, 6),
      600_000,
      () => 'x',
    )
    expect(got?.tooltip).toBe('Deploy')
  })
})
