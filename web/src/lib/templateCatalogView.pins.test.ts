import { describe, expect, it } from 'vitest'
import { pinTemplates } from './templateCatalogView'

const list = ['a', 'b', 'c', 'd'].map((id) => ({ id }))
const ids = (v: { id: string }[]) => v.map((x) => x.id)

describe('pinTemplates', () => {
  it('puts recent first, newest first, then favorites, keeping the rest in order', () => {
    const out = pinTemplates(list, { favorites: ['b'], recent: ['d', 'c'] })
    expect(ids(out)).toEqual(['d', 'c', 'b', 'a'])
  })

  it('keeps the order when nothing is stored', () => {
    expect(pinTemplates(list, undefined)).toBe(list)
  })
})
