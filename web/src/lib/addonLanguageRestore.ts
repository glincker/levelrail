// The language detector runs before the add-ons list loads and drops codes it does not know,
// so an add-on choice is kept under its own key and re-applied once the list is in.
const STORED_KEY = 'levelrail-addon-language'

export function readAddonLanguage(): string {
  try {
    return window.localStorage.getItem(STORED_KEY) ?? ''
  } catch {
    return ''
  }
}

export function rememberAddonLanguage(code: string): void {
  try {
    window.localStorage.setItem(STORED_KEY, code)
  } catch {
    // Without storage the account preference still restores it.
  }
}

export function forgetAddonLanguage(): void {
  try {
    window.localStorage.removeItem(STORED_KEY)
  } catch {
    // Nothing to clear without storage.
  }
}

export interface AddonPick {
  account: string
  stored: string
  /** Locale codes of installed add-on packs that are not bundled. */
  installed: readonly string[]
  current: string
}

/** Installed add-on code the user prefers (account first, then this browser), or null when none or already active. */
export function pickAddonLanguage(p: AddonPick): string | null {
  for (const want of [p.account, p.stored]) {
    if (!want) continue
    const hit = p.installed.find((c) => c.toLowerCase() === want.toLowerCase())
    if (hit) return hit === p.current ? null : hit
  }
  return null
}
