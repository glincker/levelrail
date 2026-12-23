import { describe, expect, it } from 'vitest'
import { defaultTemplateDomain, dnsLabel } from './templateDomainDefaults'

const label = (d: string) => d.split('.')[0] ?? ''

describe('defaultTemplateDomain', () => {
  it('prefills slug and slug-service under the base domain', () => {
    expect(defaultTemplateDomain('wiki', 'web', 0, 'lab.example.com')).toBe(
      'wiki.lab.example.com',
    )
    expect(defaultTemplateDomain('wiki', 'web', 1, 'lab.example.com')).toBe(
      'wiki-web.lab.example.com',
    )
    expect(defaultTemplateDomain('wiki', 'web', 0, '')).toBe('')
  })

  it('keeps a long label within 63 chars and valid', () => {
    const d = defaultTemplateDomain(
      'a'.repeat(40),
      `${'b-'.repeat(30)}`,
      1,
      'x.io',
    )
    expect(label(d).length).toBeLessThanOrEqual(63)
    expect(label(d)).toMatch(/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/)
  })

  it('keeps two long services unique', () => {
    const slug = 'n'.repeat(40)
    const a = defaultTemplateDomain(slug, `${'s'.repeat(40)}-one`, 1, 'x.io')
    const b = defaultTemplateDomain(slug, `${'s'.repeat(40)}-two`, 2, 'x.io')
    expect(a).not.toBe(b)
    expect(dnsLabel(label(a))).toBe(label(a))
  })
})
