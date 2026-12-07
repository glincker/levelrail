import { describe, expect, it } from 'vitest'
import { pseudoResource, pseudoString } from './pseudo'

describe('pseudo locale', () => {
  it('accents letters, brackets and grows the text', () => {
    const out = pseudoString('Save changes')
    expect(out.startsWith('[')).toBe(true)
    expect(out.endsWith(']')).toBe(true)
    expect(out).toContain('Šàṽé')
    expect(out.length).toBeGreaterThanOrEqual('Save changes'.length * 1.3)
  })

  it('leaves placeholders and tags untouched', () => {
    const out = pseudoString('{{count}} apps in <b>{{name}}</b> $t(common:ok)')
    expect(out).toContain('{{count}}')
    expect(out).toContain('{{name}}')
    expect(out).toContain('<b>')
    expect(out).toContain('$t(common:ok)')
  })

  it('transforms nested resources', () => {
    expect(pseudoResource({ a: { b: 'x' }, n: 1 })).toEqual({
      a: { b: '[ẋ~]' },
      n: 1,
    })
  })
})
