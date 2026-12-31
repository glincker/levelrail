// Add-on language packs: the installed list is fetched once per session and only when a locale has no bundled loader.
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface InstalledAddon {
  kind: string
  id: string
  version: string
}

const LANG_PREFIX = 'lang-'

let listPromise: Promise<InstalledAddon[] | null> | null = null

export function resetAddonCache(): void {
  listPromise = null
}

async function fetchList(): Promise<InstalledAddon[] | null> {
  const res = await fetch('/api/v1/addons')
  if (!res.ok) {
    // 404 or 501 means add-ons are switched off on this server: stay settled for the session.
    if (res.status === 404 || res.status === 501) return null
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `add-ons request failed: ${res.status}`),
    )
  }
  const body: unknown = await res.json()
  return Array.isArray(body) ? (body as InstalledAddon[]) : null
}

/** Installed add-ons, or null when the feature is off. Rejects when the list could not be read. Cached per session. */
export function loadInstalledAddonsStrict(): Promise<InstalledAddon[] | null> {
  if (!listPromise) {
    const next = fetchList()
    listPromise = next
    // A failure may be transient, so let the next call retry.
    next.catch(() => {
      if (listPromise === next) listPromise = null
    })
  }
  return listPromise
}

/** Like loadInstalledAddonsStrict, with a failed read as null. */
export function loadInstalledAddons(): Promise<InstalledAddon[] | null> {
  return loadInstalledAddonsStrict().catch(() => null)
}

/** Locale tag of a language pack (lang-pt-br becomes pt-BR), or null for other kinds. */
export function addonLocale(a: InstalledAddon): string | null {
  if (a.kind !== 'language' || !a.id.startsWith(LANG_PREFIX)) return null
  const tag = a.id.slice(LANG_PREFIX.length)
  try {
    return Intl.getCanonicalLocales(tag)[0] ?? null
  } catch {
    return null
  }
}

export function addonLocales(list: InstalledAddon[] | null): string[] {
  return (list ?? []).flatMap((a) => addonLocale(a) ?? [])
}

/** Fetches one namespace of an installed pack; rejects when the locale is not installed or the file is missing. */
export async function fetchAddonNamespace(
  locale: string,
  namespace: string,
): Promise<{ default: object }> {
  const list = await loadInstalledAddons()
  const wanted = locale.toLowerCase()
  if (!addonLocales(list).some((l) => l.toLowerCase() === wanted)) {
    throw new Error(`no add-on for ${locale}`)
  }
  const res = await fetch(
    `/api/v1/addons/lang/${encodeURIComponent(locale)}/${encodeURIComponent(namespace)}.json`,
  )
  if (!res.ok) throw new Error(`add-on file ${res.status}`)
  return { default: (await res.json()) as object }
}

interface LanguageOptions {
  options: { supportedLngs?: false | readonly string[] }
}

/** Lets i18next switch to installed add-on codes; idempotent. */
export function registerLanguages(
  i18n: LanguageOptions,
  codes: string[],
): void {
  const current = i18n.options.supportedLngs
  if (!current || codes.every((c) => current.includes(c))) return
  i18n.options.supportedLngs = [
    ...current.filter((c) => c !== 'cimode'),
    ...codes.filter((c) => !current.includes(c)),
    'cimode',
  ]
}
