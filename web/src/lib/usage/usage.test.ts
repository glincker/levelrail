import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { beforeEach, describe, expect, it } from 'vitest'
import { GLOBAL_NAV_GROUPS } from '@/components/shell/navModel'
import { WIDGET_IDS } from '@/lib/dashboardLayout'
import { EMPTY_NAV_PREFS } from '@/lib/navPrefs'
import { settingsNavSections } from '@/lib/settingsNav'
import { arrange, rankFirst } from './arrange'
import { readLocalDoc, writeLocalDoc } from './layoutDoc'
import { LAYOUT_KEYS } from './localStore'
import { MODES, normalizeMode, LEGACY_MODES } from './modes'
import { arrangeNav } from './nav'
import { RANKING } from './ranking'

const sorted = (ids: readonly string[]) => [...ids].sort()
const groupIds = GLOBAL_NAV_GROUPS.map((g) => g.id)
const itemIds = GLOBAL_NAV_GROUPS.flatMap((g) => g.items.map((i) => i.id))
const areaIds = settingsNavSections.map((s) => s.id)
const categories = [
  ...new Set(Object.values(RANKING).flatMap((r) => r.templateCategories ?? [])),
  'Unranked',
]

describe.each(MODES)('%s ranking', (mode) => {
  const ranking = RANKING[mode]

  it('keeps every id reachable', () => {
    const nav = arrangeNav(GLOBAL_NAV_GROUPS, EMPTY_NAV_PREFS, ranking)
    expect(
      sorted([
        ...nav.groups.flatMap((g) => g.items.map((i) => i.id)),
        ...nav.more.map((i) => i.id),
      ]),
    ).toEqual(sorted(itemIds))
    const cards = arrange(WIDGET_IDS, {
      order: ranking.cards,
      more: ranking.cardsMore,
    })
    expect(sorted([...cards.primary, ...cards.more])).toEqual(
      sorted(WIDGET_IDS),
    )
    expect(sorted(rankFirst(areaIds, ranking.settingsAreas))).toEqual(
      sorted(areaIds),
    )
    expect(sorted(rankFirst(categories, ranking.templateCategories))).toEqual(
      sorted(categories),
    )
  })

  it('ranks only ids that exist', () => {
    const known: [readonly string[] | undefined, readonly string[]][] = [
      [ranking.navGroups, groupIds],
      [Object.keys(ranking.navItems ?? {}), groupIds],
      [Object.values(ranking.navItems ?? {}).flat(), itemIds],
      [ranking.navMore, itemIds],
      [ranking.cards, WIDGET_IDS],
      [ranking.cardsMore, WIDGET_IDS],
      [ranking.settingsAreas, areaIds],
    ]
    for (const [ranked, ids] of known) {
      expect((ranked ?? []).filter((id) => !ids.includes(id))).toEqual([])
    }
  })
})

describe('hybrid and legacy values', () => {
  it('leaves the sidebar and cards exactly as without modes', () => {
    for (const mode of ['', ...LEGACY_MODES]) {
      const ranking = RANKING[normalizeMode(mode)]
      const nav = arrangeNav(GLOBAL_NAV_GROUPS, EMPTY_NAV_PREFS, ranking)
      expect(nav.more).toEqual([])
      expect(nav.groups.flatMap((g) => g.items.map((i) => i.id))).toEqual(
        itemIds,
      )
      expect(arrange(WIDGET_IDS, { order: ranking.cards }).primary).toEqual([
        ...WIDGET_IDS,
      ])
    }
  })
})

describe('local layout keys', () => {
  beforeEach(() => window.localStorage.clear())

  it('imports choices saved by earlier releases and writes them back', () => {
    expect(readLocalDoc()).toBeUndefined()
    window.localStorage.setItem(LAYOUT_KEYS.navPins, '["apps"]')
    window.localStorage.setItem(
      LAYOUT_KEYS.nav,
      JSON.stringify({ hiddenItems: ['alerts'] }),
    )
    const doc = readLocalDoc()
    expect(doc?.navPins).toEqual(['apps'])
    expect(doc?.nav?.items?.hidden).toEqual(['alerts'])
    window.localStorage.clear()
    writeLocalDoc(doc)
    expect(readLocalDoc()).toEqual(doc)
  })
})

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name)
    if (e.isDirectory()) return sources(path)
    return /(?<!\.test)\.tsx?$/.test(e.name) ? [path] : []
  })
}

it('keeps mode conditionals out of components and routes', () => {
  const offenders = ['src/components', 'src/routes']
    .flatMap(sources)
    .filter((f) =>
      /\bmode [!=]== '(server|home|hybrid|computer)'/.test(
        readFileSync(f, 'utf8'),
      ),
    )
  expect(offenders).toEqual([])
})
