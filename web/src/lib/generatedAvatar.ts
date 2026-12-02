// Deterministic generated avatars: the same id and name always give the same art, no randomness.

export const AVATAR_STYLES = [
  'solid',
  'duotone',
  'identicon',
  'rings',
  'stripes',
  'dots',
] as const
export type AvatarStyle = (typeof AVATAR_STYLES)[number]

export interface GeneratedAvatarSpec {
  initials: string
  base: string
  ink: string
  accent: string
  /** 5x5 mirrored cell grid, row-major, for the identicon. */
  cells: boolean[]
}

function hash(seed: string): number {
  let h = 5381
  for (let i = 0; i < seed.length; i += 1) {
    h = ((h << 5) + h + seed.charCodeAt(i)) >>> 0
  }
  return h
}

function initialsOf(name: string): string {
  const words = name
    .replace(/@.*$/, '')
    .split(/[\s._-]+/)
    .filter((w) => w !== '')
  const first = Array.from(words[0] ?? '?')[0] ?? '?'
  const last =
    words.length > 1 ? Array.from(words[words.length - 1] ?? '')[0] : ''
  return (first + (last ?? '')).toUpperCase()
}

export function generatedAvatarSpec(
  id: string,
  name: string,
): GeneratedAvatarSpec {
  const h = hash(`${id}|${name}`)
  const hue = h % 360
  const cells: boolean[] = []
  let bits = hash(id)
  for (let row = 0; row < 5; row += 1) {
    const left = [0, 1, 2].map(() => {
      bits = (bits * 1103515245 + 12345) >>> 0
      return (bits >>> 16) % 2 === 0
    })
    cells.push(
      left[0] ?? false,
      left[1] ?? false,
      left[2] ?? false,
      left[1] ?? false,
      left[0] ?? false,
    )
  }
  return {
    initials: initialsOf(name),
    base: `hsl(${hue} 45% 38%)`,
    ink: `hsl(${hue} 60% 96%)`,
    accent: `hsl(${(hue + 40) % 360} 55% 62%)`,
    cells,
  }
}

const STORE_PREFIX = 'avatar-style:'

export function readAvatarStyle(key: string): AvatarStyle | null {
  try {
    const v = window.localStorage.getItem(STORE_PREFIX + key)
    return (AVATAR_STYLES as readonly string[]).includes(v ?? '')
      ? (v as AvatarStyle)
      : null
  } catch {
    return null
  }
}

export function writeAvatarStyle(key: string, style: AvatarStyle): void {
  try {
    window.localStorage.setItem(STORE_PREFIX + key, style)
  } catch {
    // A blocked store only loses the choice on reload.
  }
}
