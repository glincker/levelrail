import { parseVersion } from '@/lib/versionLabel'
import type { ReleaseHistory } from '@/queries/releases'
import type { SelfUpgradeAttempt } from '@/queries/selfUpgrade'

export interface PastVersion {
  version: string
  publishedAt?: string
}

export const PAST_VERSION_COUNT = 3
const MAX_VERSION_CHARS = 18

/** shortVersion keeps a build name readable; callers reveal the full value. */
export function shortVersion(value: string): string {
  const p = parseVersion(value)
  if (p.kind === 'dev') return `${p.base} +${p.commits}`
  return value.length > MAX_VERSION_CHARS
    ? `${value.slice(0, MAX_VERSION_CHARS - 4)}...`
    : value
}

interface Parsed {
  nums: number[]
  pre: string
}

function parse(value: string): Parsed | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?/.exec(value)
  if (!m) return null
  return { nums: [Number(m[1]), Number(m[2]), Number(m[3])], pre: m[4] ?? '' }
}

function compare(a: Parsed, b: Parsed): number {
  for (let i = 0; i < 3; i++) {
    const d = (a.nums[i] ?? 0) - (b.nums[i] ?? 0)
    if (d !== 0) return d
  }
  if (a.pre === b.pre) return 0
  if (a.pre === '') return 1
  if (b.pre === '') return -1
  return a.pre.localeCompare(b.pre, 'en', { numeric: true })
}

/** pastVersions lists real older versions, newest first: releases, then versions this server ran. */
export function pastVersions(
  history: ReleaseHistory | undefined,
  attempts: SelfUpgradeAttempt[] | undefined,
  current: string,
): PastVersion[] {
  const running = parseVersion(current)
  const dev = running.kind === 'dev'
  const base = parse(dev ? running.base : current)
  const seen = new Map<string, PastVersion & { parsed: Parsed }>()
  const add = (version: string, publishedAt?: string) => {
    const parsed = parse(version)
    const key = version.replace(/^v/, '')
    if (!parsed || parseVersion(version).kind !== 'release' || seen.has(key))
      return
    if (key === current.replace(/^v/, '')) return
    // A development build sits after its base release, so the base is past too.
    if (base) {
      const d = compare(parsed, base)
      if (dev ? d > 0 : d >= 0) return
    }
    seen.set(key, { version, publishedAt, parsed })
  }
  // Without a comparable version only what this server really ran is known to be past.
  if (base) {
    for (const r of [
      ...(history?.releases ?? []),
      ...(history?.retained_only ?? []),
    ])
      add(r.version, r.published_at || undefined)
  }
  for (const a of attempts ?? []) {
    if (a.outcome === 'succeeded') add(a.from_version)
  }
  return [...seen.values()]
    .sort((a, b) => compare(b.parsed, a.parsed))
    .slice(0, PAST_VERSION_COUNT)
    .map(({ version, publishedAt }) => ({ version, publishedAt }))
}

// ref: 9a72e4fea8d4
