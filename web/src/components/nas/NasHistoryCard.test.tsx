import { describe, expect, it } from 'vitest'
import { seriesPath } from './nasSeries'

const at = (minute: number) => `2026-12-01T00:0${String(minute)}:00Z`

describe('seriesPath', () => {
  it('breaks the line where the NAS was unreachable', () => {
    const sample = (minute: number, temp: number) => ({
      checked_at: at(minute),
      reachable: temp > 0,
      status: 'ok',
      max_disk_temp_c: temp || undefined,
    })
    const path = seriesPath(
      [sample(0, 30), sample(1, 0), sample(2, 40)],
      'max_disk_temp_c',
      {
        from: Date.parse(at(0)),
        to: Date.parse(at(2)),
        max: 40,
        width: 100,
        height: 40,
      },
    )
    expect(path.match(/M/g)).toHaveLength(2)
    expect(path).not.toContain('L')
  })
})
