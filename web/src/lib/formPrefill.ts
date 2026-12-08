// Pure helpers for prefilling new-resource forms; they never overwrite user input.

const LAST_BACKUP_TARGET_KEY = 'lr.lastBackupTarget'

/** `<app>.<base>` or empty when either part is missing. */
export function subdomainFor(appName: string, baseDomain?: string): string {
  const app = appName.trim().toLowerCase()
  const base = (baseDomain ?? '')
    .trim()
    .toLowerCase()
    .replace(/^\*?\./, '')
  return app && base ? `${app}.${base}` : ''
}

/** Returns the suggestion only when the current value is blank. */
export function fillIfEmpty(current: string, suggestion: string): string {
  return current.trim() === '' ? suggestion : current
}

/** Picks the remembered target id only if it still exists in the list. */
export function pickBackupTarget(
  targets: { id: string }[],
  remembered: string | null,
): string {
  return targets.find((t) => t.id === remembered)?.id ?? ''
}

export function readLastBackupTarget(): string | null {
  try {
    return window.localStorage.getItem(LAST_BACKUP_TARGET_KEY)
  } catch {
    return null
  }
}

export function rememberBackupTarget(id: string): void {
  try {
    window.localStorage.setItem(LAST_BACKUP_TARGET_KEY, id)
  } catch {
    // Storage can be blocked; the prefill is only a convenience.
  }
}

// ref: fa4fdea34f3d
