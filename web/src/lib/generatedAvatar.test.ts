import { describe, expect, it } from 'vitest'
import {
  defaultAvatarRecipe,
  readAvatarRecipe,
  readAvatarStyle,
  seededRandom,
  writeAvatarRecipe,
} from './generatedAvatar'

const draw = (seed: string) => {
  const rand = seededRandom(seed)
  return Array.from({ length: 5 }, rand)
}

describe('generatedAvatar', () => {
  it('gives the same numbers for a seed and different ones for another', () => {
    expect(draw('u1')).toEqual(draw('u1'))
    expect(draw('u1')).not.toEqual(draw('u2'))
    expect(draw('u1').every((n) => n >= 0 && n < 1)).toBe(true)
  })

  it('maps style names stored before the redraw and ignores unknown ones', () => {
    window.localStorage.setItem('avatar-style:ann', 'rings')
    window.localStorage.setItem('avatar-style:bo', 'nope')
    expect(readAvatarStyle('ann')).toBe('orbit')
    expect(readAvatarStyle('bo')).toBeNull()
  })

  it('restores the last design and rejects damaged ones', () => {
    const recipe = { ...defaultAvatarRecipe('ann'), seed: 'x1' }
    writeAvatarRecipe('ann', recipe)
    expect(readAvatarRecipe('ann')).toEqual(recipe)
    for (const bad of ['{', 'null', '{"style":"orbit","palette":"neon"}']) {
      window.localStorage.setItem('avatar-recipe:ann', bad)
      expect(readAvatarRecipe('ann')).toBeNull()
    }
  })
})
