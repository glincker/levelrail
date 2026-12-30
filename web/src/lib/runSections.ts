// Section ids, remembered open state and hash routing for the run page.

export const RUN_SECTIONS = [
  'waterfall',
  'summary',
  'rollout',
  'statements',
] as const

export type RunSectionId = (typeof RUN_SECTIONS)[number]

export function isRunSectionId(value: string): value is RunSectionId {
  return (RUN_SECTIONS as readonly string[]).includes(value)
}

const KEY_PREFIX = 'levelrail.run.section.'

export function readSectionOpen(id: RunSectionId, fallback: boolean): boolean {
  try {
    const raw = window.localStorage.getItem(KEY_PREFIX + id)
    if (raw === 'open') return true
    if (raw === 'closed') return false
  } catch {
    // Storage can be blocked; the page works without it.
  }
  return fallback
}

export function writeSectionOpen(id: RunSectionId, open: boolean): void {
  try {
    window.localStorage.setItem(KEY_PREFIX + id, open ? 'open' : 'closed')
  } catch {
    // Not remembering is fine.
  }
}

export function sectionFromHash(hash: string): RunSectionId | null {
  const value = hash.replace(/^#/, '')
  return isRunSectionId(value) ? value : null
}

// #logs and a line permalink such as #L120 or #L120-L130 open the raw log.
export function isLogHash(hash: string): boolean {
  return /^#(logs|L\d+(-L?\d+)?)$/.test(hash)
}

export function sectionDomId(id: RunSectionId): string {
  return `run-section-${id}`
}

export function scrollBehavior(): ScrollBehavior {
  const reduced =
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  return reduced ? 'auto' : 'smooth'
}
