import { describe, expect, it } from 'vitest'
import { readReturnPath, returnTarget } from './mapReturn'

const read = (value: string) =>
  readReturnPath(`?return=${encodeURIComponent(value)}`)

describe('map return path', () => {
  it('accepts internal paths only', () => {
    expect(read('/apps?view=map')).toBe('/apps?view=map')
    for (const bad of [
      'https://evil.test/x',
      '//evil.test/x',
      '/\\evil.test',
      '/\t/evil.test',
      'javascript:alert(1)',
      'fleet',
      '',
    ]) {
      expect(read(bad), bad).toBeUndefined()
    }
    expect(readReturnPath('')).toBeUndefined()
  })

  it('keeps the map query and hash and replaces arriving', () => {
    expect(returnTarget('/apps?view=map&page=2&arriving=old#z', 'n1')).toEqual({
      to: '/apps',
      search: { view: 'map', page: 2, arriving: 'n1' },
      hash: 'z',
    })
    expect(returnTarget('/fleet')).toEqual({ to: '/fleet', search: {} })
  })
})
