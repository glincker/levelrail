// The account's layout document (internal/api/me_layout.go) and its local keys.
import { parseNavPrefs } from '@/lib/navPrefs'
import type { Delta } from './arrange'
import { LAYOUT_KEYS, readRaw, writeRaw } from './localStore'

export interface PinnedPage {
  path: string
  title: string
}

export interface LayoutDoc {
  v: 1
  nav?: {
    groups?: Delta
    items?: Delta
    itemOrder?: Record<string, readonly string[]>
  }
  navPins?: string[]
  settingsPins?: string[]
  pages?: PinnedPage[]
  cards?: Delta
}

function json(raw: string | null): unknown {
  if (!raw) return null
  try {
    return JSON.parse(raw) as unknown
  } catch {
    return null
  }
}

const strings = (v: unknown): string[] | undefined =>
  Array.isArray(v)
    ? [...new Set(v.filter((x): x is string => typeof x === 'string' && !!x))]
    : undefined

export function parsePages(raw: unknown): PinnedPage[] {
  if (!Array.isArray(raw)) return []
  return raw.flatMap((v) => {
    const p = v as Partial<PinnedPage> | null
    return typeof p?.path === 'string' && typeof p.title === 'string'
      ? [{ path: p.path, title: p.title }]
      : []
  })
}

export function parseDelta(raw: unknown): Delta {
  const r = (raw ?? {}) as Record<string, unknown>
  return {
    order: strings(r.order),
    primary: strings(r.primary),
    more: strings(r.more),
    hidden: strings(r.hidden),
  }
}

/** Composes the document from the local keys; undefined when nothing is stored. */
export function readLocalDoc(): LayoutDoc | undefined {
  const doc: LayoutDoc = { v: 1 }
  const navRaw = readRaw(LAYOUT_KEYS.nav)
  if (navRaw) {
    const p = parseNavPrefs(navRaw)
    doc.nav = {
      groups: { order: p.groupOrder, hidden: p.hiddenGroups },
      items: {
        primary: p.primaryItems,
        more: p.moreItems,
        hidden: p.hiddenItems,
      },
      itemOrder: p.itemOrder,
    }
  }
  const navPins = strings(json(readRaw(LAYOUT_KEYS.navPins)))
  if (navPins) doc.navPins = navPins
  const settingsPins = strings(json(readRaw(LAYOUT_KEYS.settingsPins)))
  if (settingsPins) doc.settingsPins = settingsPins
  const pages = parsePages(json(readRaw(LAYOUT_KEYS.pages)))
  if (pages.length > 0) doc.pages = pages
  const cards = json(readRaw(LAYOUT_KEYS.cards))
  if (cards) doc.cards = parseDelta(cards)
  return Object.keys(doc).length > 1 ? doc : undefined
}

/** Replaces the local keys with the account's copy; absent parts are cleared. */
export function writeLocalDoc(doc: LayoutDoc | undefined) {
  const put = (key: string, value: unknown) => {
    writeRaw(key, value === undefined ? null : JSON.stringify(value), true)
  }
  const nav = doc?.nav
  put(
    LAYOUT_KEYS.nav,
    nav && {
      groupOrder: nav.groups?.order ?? [],
      hiddenGroups: nav.groups?.hidden ?? [],
      primaryItems: nav.items?.primary ?? [],
      moreItems: nav.items?.more ?? [],
      hiddenItems: nav.items?.hidden ?? [],
      itemOrder: nav.itemOrder ?? {},
    },
  )
  put(LAYOUT_KEYS.navPins, doc?.navPins)
  put(LAYOUT_KEYS.settingsPins, doc?.settingsPins)
  put(LAYOUT_KEYS.pages, doc?.pages)
  put(LAYOUT_KEYS.cards, doc?.cards)
}

// ref: 83416e46403d
