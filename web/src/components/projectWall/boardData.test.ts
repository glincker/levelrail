import { describe, expect, it } from 'vitest'
import type { Deployment } from '../../types/deployment'
import { dayBuckets } from './boardData'

const dep = (at: string, status: string) =>
  ({ started_at: at, status }) as Deployment

describe('dayBuckets', () => {
  const now = new Date(2026, 0, 10, 12).getTime()

  it('counts deploys and failures per local day', () => {
    const out = dayBuckets(
      [
        dep(new Date(2026, 0, 10, 8).toISOString(), 'ready'),
        dep(new Date(2026, 0, 9, 8).toISOString(), 'failed'),
      ],
      now,
      0,
      3,
    )
    expect(out.map((d) => [d.total, d.failed])).toEqual([
      [0, 0],
      [1, 1],
      [1, 0],
    ])
  })

  it('drops days a truncated page cannot cover', () => {
    const since = new Date(2026, 0, 9, 8).getTime()
    expect(dayBuckets([], now, since, 14)).toHaveLength(2)
  })
})
