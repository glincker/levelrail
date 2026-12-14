import { describe, expect, it } from 'vitest'
import {
  brandsWithoutLogo,
  humanizeSlug,
  normalizeBrandSlug,
  resolveBrand,
} from './brandRegistry'

describe('brand registry', () => {
  it('normalises case, spaces, underscores and hyphens', () => {
    for (const raw of ['lets_encrypt', "Let's Encrypt", 'LETS-ENCRYPT']) {
      expect(normalizeBrandSlug(raw)).toBe('letsencrypt')
      expect(resolveBrand(raw).name).toBe("Let's Encrypt")
    }
    expect(resolveBrand('google_trust_services').name).toBe(
      'Google Trust Services',
    )
  })

  it('humanizes unknown slugs and tolerates empty input', () => {
    expect(resolveBrand('acme_corp-ca').name).toBe('Acme Corp Ca')
    expect(humanizeSlug('')).toBe('-')
    expect(resolveBrand(undefined).entry).toBeUndefined()
  })

  it('lists registered brands without a mark for the monogram fallback', () => {
    expect(brandsWithoutLogo()).toContain('digicert')
    expect(brandsWithoutLogo()).not.toContain('google')
  })
})
