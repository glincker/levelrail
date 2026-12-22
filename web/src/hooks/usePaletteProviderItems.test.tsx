import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import paletteEn from '../locales/en/palette.json'
import { NODE_PROVIDER_REGISTRY } from '../lib/nodeProviders/registry'
import { rankItems } from '../lib/paletteSearch'
import { ITEM_KEYWORDS } from '../lib/paletteSearchIndex'
import type { ProviderCatalogEntry } from '../lib/nodeProviders/catalog'
import { usePaletteProviderItems } from './usePaletteProviderItems'

const state = vi.hoisted(() => ({
  abilities: ['root'] as string[],
  features: ['plugins'] as string[],
  catalog: [] as unknown[],
}))

function lookup(key: string): string {
  const v = key
    .replace(/^cloud\./, '')
    .split('.')
    .reduce<unknown>(
      (cur, k) => (cur as Record<string, unknown>)[k],
      paletteEn.cloud,
    )
  return typeof v === 'string' ? v : key
}

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => lookup(k) }),
}))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('./useAbilities', () => ({
  useAbilities: () => ({
    role: state.abilities.length ? 'custom' : null,
    can: (a: string) =>
      state.abilities.includes(a) || state.abilities.includes('root'),
  }),
}))
vi.mock('./useExperimental', () => ({
  useExperimentalFeatures: () => state.features,
}))
vi.mock('../queries/providerCatalog', () => ({
  useProviderCatalog: () => ({ data: state.catalog }),
}))

function entry(
  id: string,
  name: string,
  over: Partial<ProviderCatalogEntry> = {},
): ProviderCatalogEntry {
  return {
    id,
    name,
    source: 'plugin',
    installed: true,
    logo: id,
    credentialModes: [],
    credentialFields: [],
    sizeBytes: 0,
    contractOk: true,
    trustTier: '',
    publisher: '',
    license: '',
    egressHosts: [],
    abilities: [],
    summary: '',
    links: { docsHome: '', consoleHome: '' },
    scopes: [],
    ...over,
  }
}

function search(q: string): string[] {
  const { result } = renderHook(() => usePaletteProviderItems())
  return rankItems(result.current, q, (i) => i.keywords).map((i) => i.key)
}

describe('usePaletteProviderItems', () => {
  beforeEach(() => {
    state.abilities = ['root']
    state.features = ['plugins']
    state.catalog = [
      entry('scaleway', 'Scaleway'),
      entry('fakecloud', 'Fake cloud', {
        installed: false,
        source: 'installable',
      }),
    ]
  })

  it('finds the actions and pages for each owner query', () => {
    expect(search('cloud')).toContain('action-connect-cloud')
    expect(search('provider')).toContain('action-connect-cloud')
    expect(search('plugin')).toContain('action-install-plugin')
    expect(search('marketplace')).toContain('action-install-plugin')
    expect(search('install')).toContain('action-install-plugin')
    expect(search('budget')).toContain('action-spend-budget')
    expect(search('add server')).toContain('action-add-server')
  })

  it('has a provider entry per registry id and per catalog plugin', () => {
    const { result } = renderHook(() => usePaletteProviderItems())
    const keys = result.current.map((i) => i.key)
    for (const e of NODE_PROVIDER_REGISTRY)
      expect(keys).toContain(`provider-${e.id}`)
    expect(search('scaleway')).toContain('provider-scaleway')
    expect(search('fake')).toContain('provider-fakecloud')
    expect(search('hetzner')).toContain('provider-hetzner')
  })

  it('never duplicates a key or shadows a built in provider', () => {
    state.catalog = [
      entry('hetzner', 'Hetzner', { source: 'builtin' }),
      entry('scaleway', 'Scaleway'),
      entry('scaleway', 'Scaleway'),
    ]
    const { result } = renderHook(() => usePaletteProviderItems())
    const keys = result.current.map((i) => i.key)
    expect(new Set(keys).size).toBe(keys.length)
  })

  it('indexes the settings pages with provider and marketplace words', () => {
    expect(ITEM_KEYWORDS['settings-node-providers']).toContain('scaleway')
    expect(ITEM_KEYWORDS['settings-plugins']).toContain('marketplace')
  })

  it('gates by ability and by the plugins flag', () => {
    state.abilities = ['read']
    const { result } = renderHook(() => usePaletteProviderItems())
    const keys = result.current.map((i) => i.key)
    expect(keys).not.toContain('action-install-plugin')
    expect(keys).not.toContain('action-add-server')
    expect(keys).not.toContain('provider-fakecloud')
    expect(keys).toContain('provider-scaleway')

    state.abilities = ['root']
    state.features = []
    const locked = renderHook(() => usePaletteProviderItems()).result.current
    const install = locked.find((i) => i.key === 'action-install-plugin')
    expect(install?.locked).toBe(true)
  })
})
