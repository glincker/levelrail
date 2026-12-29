import { describe, expect, it } from 'vitest'
import { localeChunkName, withoutLocaleChunks } from './localeGroups.js'

const id = (lang: string, ns: string) =>
  `/repo/web/src/locales/${lang}/${ns}.json`

describe('localeChunkName', () => {
  it('groups an area per language', () => {
    expect(localeChunkName(id('de', 'nodes'))).toBe('locale-de-node')
    expect(localeChunkName(id('de', 'nodeMove'))).toBe('locale-de-node')
    expect(localeChunkName(id('en', 'nodeMove'))).toBe('locale-en-node')
  })

  it('leaves boot namespaces and other modules alone', () => {
    expect(localeChunkName(id('en', 'common'))).toBeNull()
    expect(localeChunkName(id('en', 'dashboard'))).toBeNull()
    expect(localeChunkName('/repo/web/src/lib/utils.ts')).toBeNull()
  })
})

describe('withoutLocaleChunks', () => {
  it('drops only locale chunks from a preload list', () => {
    expect(
      withoutLocaleChunks([
        'assets/locale-de-node-a1.js',
        'assets/vendor-b2.js',
      ]),
    ).toEqual(['assets/vendor-b2.js'])
  })
})
