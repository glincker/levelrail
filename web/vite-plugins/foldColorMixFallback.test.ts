import { describe, expect, it } from 'vitest'
import { foldColorMixFallback } from './foldColorMixFallback.js'

const W = '@supports (color:color-mix(in lab, red, red)){'

describe('foldColorMixFallback', () => {
  it('keeps only the color-mix rule when the fallback matches', () => {
    const css = `.a{x:1}.b\\/40{border-color:#fb2c3666}${W}.b\\/40{border-color:color-mix(in oklab, red 40%, transparent)}}.c{y:2}`
    expect(foldColorMixFallback(css)).toBe(
      '.a{x:1}.b\\/40{border-color:color-mix(in oklab, red 40%, transparent)}.c{y:2}',
    )
  })

  it('leaves a fallback with different properties in place', () => {
    const css = `.b{color:red}${W}.b{border-color:blue}}`
    expect(foldColorMixFallback(css)).toBe('.b{color:red}.b{border-color:blue}')
  })
})
