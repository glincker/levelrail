import { beforeEach, describe, expect, it } from 'vitest'
import {
  AVATAR_STYLES,
  generatedAvatarSpec,
  readAvatarStyle,
  writeAvatarStyle,
} from './generatedAvatar'

describe('generatedAvatar', () => {
  beforeEach(() => window.localStorage.clear())

  it('is deterministic for the same id and name', () => {
    expect(generatedAvatarSpec('u1', 'Ann Lee')).toEqual(
      generatedAvatarSpec('u1', 'Ann Lee'),
    )
    expect(generatedAvatarSpec('u1', 'Ann Lee').initials).toBe('AL')
  })

  it('mirrors the identicon grid and differs per id', () => {
    const a = generatedAvatarSpec('u1', 'A').cells
    expect(a).toHaveLength(25)
    expect(a[0]).toBe(a[4])
    expect(a).not.toEqual(generatedAvatarSpec('u2', 'A').cells)
  })

  it('stores the chosen style per key and ignores unknown values', () => {
    expect(readAvatarStyle('ann')).toBeNull()
    writeAvatarStyle('ann', 'rings')
    expect(readAvatarStyle('ann')).toBe('rings')
    window.localStorage.setItem('avatar-style:bo', 'nope')
    expect(readAvatarStyle('bo')).toBeNull()
    expect(AVATAR_STYLES).toHaveLength(6)
  })
})
