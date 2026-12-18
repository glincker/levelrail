import { describe, expect, it } from 'vitest'
import { fixSummary } from './fixSummary'

const base = {
  summary: 'Add an A record. Your connected Cloudflare account can create it.',
  kind: 'auto' as const,
}

describe('fixSummary', () => {
  it('drops the connected account line when the zone is not managed', () => {
    expect(fixSummary(base, 'Add this record at your DNS provider.')).toBe(
      'Add an A record. Add this record at your DNS provider.',
    )
  })

  it('keeps the connected account line for an owned zone', () => {
    expect(fixSummary({ ...base, zone_managed: true }, 'neutral')).toBe(
      base.summary,
    )
  })
})
