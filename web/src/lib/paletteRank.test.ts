import { describe, expect, it } from 'vitest'
import paletteEn from '../locales/en/palette.json'
import paletteSettingsEn from '../locales/en/paletteSettings.json'
import settingsEn from '../locales/en/settings.json'
import commonEn from '../locales/en/common.json'
import {
  mergeSettingsEntries,
  navModelEntries,
  THEME_ACTION,
} from '../components/commandPaletteData'
import { PALETTE_FIELDS } from './paletteFields'
import { arrangeResults, strictScore, type Rankable } from './paletteRank'
import { visibleSettingsSections } from './settingsNav'
import { settingsPaletteEntries } from './settingsPaletteEntries'

type Labels = Record<string, { title: string; description: string } | undefined>

const navItems: Labels = settingsEn.nav.items
const extraItems: Labels = paletteSettingsEn.items
const areas: Record<string, { title: string } | undefined> =
  settingsEn.nav.areas
const shellNav: Record<string, unknown> = commonEn.shell.nav

const sections = visibleSettingsSections().map((s) => ({
  id: s.id,
  title: areas[s.id]?.title ?? s.id,
  description: '',
  items: s.items.map((i) => ({
    ...i,
    locked: false,
    title: navItems[i.id]?.title ?? extraItems[i.id]?.title ?? i.id,
    description:
      navItems[i.id]?.description ?? extraItems[i.id]?.description ?? '',
  })),
}))
const merged = mergeSettingsEntries(settingsPaletteEntries(sections))
const items: Rankable[] = [
  ...merged,
  ...navModelEntries(merged, (id, fallback) => {
    const label = shellNav[id]
    return typeof label === 'string' ? label : fallback
  }),
  ...PALETTE_FIELDS.map((f) => ({
    key: `field-${f.id}`,
    group: 'Settings',
    ...paletteEn.fields[f.id],
  })),
  THEME_ACTION,
]

const firstKey = (query: string) =>
  arrangeResults({ query, items })[0]?.items[0]?.key

describe('palette ranking', () => {
  it.each([
    ['domain', 'nav-domains'],
    ['Domains', 'nav-domains'],
    ['url', 'settings-platform-dashboard-address'],
    ['dashboard url', 'settings-platform-dashboard-address'],
    ['passkey', 'field-passkeys'],
    ['password', 'field-password'],
    ['pasword', 'field-password'],
    ['tunnel', 'settings-cloudflare-tunnel'],
    ['tunel', 'settings-cloudflare-tunnel'],
    ['https', 'settings-platform-enable-https'],
    ['port', 'nav-firewall'],
    ['folder', 'settings-network-shares'],
    ['volume', 'nav-storage'],
    ['invite', 'field-invite'],
    ['user', 'settings-users'],
    ['backup', 'nav-backups'],
    ['update', 'settings-updates'],
    ['dark mode', 'field-theme'],
    ['nas', 'nav-nas'],
    ['2fa', 'field-two-factor'],
    ['api key', 'settings-tokens'],
    ['databases', 'nav-databases'],
    ['firewall', 'nav-firewall'],
  ])('%s opens %s first', (query, key) => {
    expect(firstKey(query)).toBe(key)
  })

  it('leads with the app or action the user named', () => {
    const app = { key: 'hit-app:shop', label: 'shop-web', group: 'app' }
    const restart = {
      key: 'hit-action:restart',
      label: 'Restart shop-web',
      group: 'action',
    }
    const first = (query: string, kind: string, item: Rankable) =>
      arrangeResults({ query, items, resources: [{ kind, items: [item] }] })[0]
        ?.items[0]?.key
    expect(first('shop', 'app', app)).toBe(app.key)
    expect(first('restart', 'action', restart)).toBe(restart.key)
  })

  it('keeps docs and templates under pages, capped', () => {
    const doc = { key: 'd', label: 'Backups runbook', group: 'doc' }
    const templates = Array.from({ length: 9 }, (_, i) => ({
      key: `t${i}`,
      label: `Backup tool ${i}`,
      group: 'Templates',
    }))
    const out = arrangeResults<Rankable>({
      query: 'backup',
      items,
      resources: [{ kind: 'doc', items: [doc] }],
      templates,
    })
    expect(out.map((s) => s.id)).toEqual(['best', 'doc', 'template'])
    expect(out.at(-1)?.items).toHaveLength(3)
  })
})

describe('strictScore filler and verbs', () => {
  it('ignores filler and never matches a verb inside a word', () => {
    expect(strictScore('why is my site down', 'MySQL', 'database')).toBeNull()
    expect(strictScore('start api', 'Restart api')).toBeNull()
    expect(strictScore('restart api', 'Restart api')).not.toBeNull()
  })
})
