import { describe, expect, it } from 'vitest'
import { logsAround } from '../lib/observabilitySearch'

describe('logsAround', () => {
  it('opens log search on five minutes either side of the event', () => {
    expect(logsAround('2026-10-29T10:00:00Z')).toEqual({
      tab: 'search',
      from: '2026-10-29T09:55:00.000Z',
      to: '2026-10-29T10:05:00.000Z',
    })
    expect(logsAround('nonsense')).toEqual({ tab: 'search' })
  })
})
