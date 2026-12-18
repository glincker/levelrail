import { describe, expect, it } from 'vitest'
import { middleEllipsis } from './nodeLabel'

describe('middleEllipsis', () => {
  it('leaves short labels alone', () => {
    expect(middleEllipsis('docs-site', 18)).toBe('docs-site')
  })
  it('keeps the unique suffix of long siblings', () => {
    const a = middleEllipsis('kiosk-ui-pi-site-1', 12)
    const b = middleEllipsis('kiosk-ui-pi-site-2', 12)
    expect(a).not.toBe(b)
    expect(a.length).toBe(12)
    expect(a).toContain('…')
  })
})

describe('middleEllipsis hostnames', () => {
  it('keeps the first label of a domain', () => {
    expect(middleEllipsis('docs.demo.levelrail.com', 11)).toBe('docs…com')
    expect(middleEllipsis('www-marketing.demo.levelrail.com', 11)).not.toBe(
      middleEllipsis('docs.demo.levelrail.com', 11),
    )
  })
})
