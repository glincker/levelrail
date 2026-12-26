import { describe, expect, it } from 'vitest'
import { domainPath } from './attention'
import { attentionHref } from './attentionSummary'

describe('certificate attention links', () => {
  it('opens the named domain and falls back to the list', () => {
    expect(attentionHref({ kind: 'domain', name: 'a.example.com' })).toBe(
      '/domains/a.example.com',
    )
    expect(domainPath('*.example.com')).toBe('/domains')
    expect(domainPath()).toBe('/domains')
  })
})
