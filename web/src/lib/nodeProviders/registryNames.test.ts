import { describe, expect, it } from 'vitest'
import { isBrandIconName } from '@/components/BrandIcon'
import extensionsEn from '../../locales/en/extensions.json'
import { NODE_PROVIDER_REGISTRY } from './registry'

describe('built in provider registry', () => {
  it.each(NODE_PROVIDER_REGISTRY.map((e) => [e.id, e] as const))(
    '%s has a display name and a thesvg logo',
    (id, entry) => {
      expect(entry.label).not.toBe('')
      expect(entry.label).not.toBe(id)
      expect(entry.nameKey).not.toBe('')
      expect(isBrandIconName(entry.brand)).toBe(true)
    },
  )

  it.each(NODE_PROVIDER_REGISTRY.map((e) => [e.id, e] as const))(
    '%s has a fallback summary line',
    (id) => {
      expect(
        (extensionsEn.intro.summary as Record<string, string>)[id],
      ).toBeTruthy()
    },
  )
})
