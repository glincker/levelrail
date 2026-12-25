// Generated avatars: the same seed, style and colors always give the same art.

export const AVATAR_STYLES = [
  'monogram',
  'aurora',
  'orbit',
  'prism',
  'waves',
  'bloom',
  'rails',
  'pixels',
  'buddy',
] as const
export type AvatarStyle = (typeof AVATAR_STYLES)[number]

const tones = <N extends string>(name: N) =>
  [
    `var(--avatar-${name}-1)`,
    `var(--avatar-${name}-2)`,
    `var(--avatar-${name}-3)`,
  ] as const

// Values live in styles/avatar-tokens.css.
export const AVATAR_PALETTES = {
  violet: tones('violet'),
  ocean: tones('ocean'),
  forest: tones('forest'),
  ember: tones('ember'),
  rose: tones('rose'),
  dusk: tones('dusk'),
  mint: tones('mint'),
  graphite: tones('graphite'),
} as const
export type AvatarPalette = keyof typeof AVATAR_PALETTES
export const AVATAR_PALETTE_NAMES = Object.keys(
  AVATAR_PALETTES,
) as AvatarPalette[]

export interface AvatarRecipe {
  style: AvatarStyle
  seed: string
  palette: AvatarPalette
}

function hash(seed: string): number {
  let h = 5381
  for (let i = 0; i < seed.length; i += 1) {
    h = ((h << 5) + h + seed.charCodeAt(i)) >>> 0
  }
  return h
}

/** A small seeded generator (mulberry32) giving numbers from 0 up to 1. */
export function seededRandom(seed: string): () => number {
  let a = hash(seed)
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = Math.imul(a ^ (a >>> 15), a | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

export function defaultAvatarPalette(seed: string): AvatarPalette {
  return (
    AVATAR_PALETTE_NAMES[hash(seed) % AVATAR_PALETTE_NAMES.length] ?? 'violet'
  )
}

export function defaultAvatarRecipe(seed: string): AvatarRecipe {
  return { style: 'aurora', seed, palette: defaultAvatarPalette(seed) }
}

const STYLE_PREFIX = 'avatar-style:'
const RECIPE_PREFIX = 'avatar-recipe:'

// Names used before the art was redrawn, still in some browsers.
const RENAMED: Record<string, AvatarStyle> = {
  solid: 'monogram',
  duotone: 'prism',
  identicon: 'pixels',
  rings: 'orbit',
  stripes: 'waves',
  dots: 'bloom',
}

function toStyle(v: unknown): AvatarStyle | null {
  if (typeof v !== 'string') return null
  return AVATAR_STYLES.find((s) => s === v) ?? RENAMED[v] ?? null
}

/** The style picked in this browser before generated avatars were saved to the account. */
export function readAvatarStyle(key: string): AvatarStyle | null {
  try {
    return toStyle(window.localStorage.getItem(STYLE_PREFIX + key))
  } catch {
    return null
  }
}

/** The last design saved from this browser, so the picker reopens where it was left. */
export function readAvatarRecipe(key: string): AvatarRecipe | null {
  try {
    const raw: unknown = JSON.parse(
      window.localStorage.getItem(RECIPE_PREFIX + key) ?? 'null',
    )
    if (typeof raw !== 'object' || raw === null) return null
    const { style, seed, palette } = raw as Record<string, unknown>
    const s = toStyle(style)
    const p = AVATAR_PALETTE_NAMES.find((n) => n === palette)
    return s && p && typeof seed === 'string'
      ? { style: s, seed, palette: p }
      : null
  } catch {
    return null
  }
}

export function writeAvatarRecipe(key: string, recipe: AvatarRecipe): void {
  try {
    window.localStorage.setItem(RECIPE_PREFIX + key, JSON.stringify(recipe))
  } catch {
    // A blocked store only loses the starting point of the next edit.
  }
}
