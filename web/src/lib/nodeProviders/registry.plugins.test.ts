import { describe, expect, it } from 'vitest'
import {
  NODE_PROVIDER_REGISTRY,
  mergeProviderList,
  pluginProviderEntries,
} from './registry'

const plugins = [
  { name: 'ovh', kind: 'cloud_provider', state: 'enabled' as const },
  { name: 'upcloud', kind: 'cloud_provider', state: 'disabled' as const },
  { name: 'gone', kind: 'cloud_provider', state: 'removing' as const },
  { name: 'dns', kind: 'dns_provider', state: 'enabled' as const },
]
const catalog = [
  {
    id: 'scaleway',
    name: 'Scaleway',
    categories: ['cloud_provider'],
    installed: false,
  },
  { id: 'ovh', name: 'OVH', categories: ['cloud_provider'], installed: true },
  { id: 'notify', name: 'Notify', categories: ['alerts'], installed: false },
]

describe('plugin provider entries', () => {
  it('maps install states and ignores other kinds and categories', () => {
    const out = pluginProviderEntries(plugins, catalog)
    expect(out.map((p) => [p.id, p.state])).toEqual([
      ['ovh', 'enabled'],
      ['upcloud', 'installed'],
      ['scaleway', 'available'],
    ])
  })

  it('is empty when nothing declares a provider capability', () => {
    expect(
      pluginProviderEntries(
        [{ name: 'dns', kind: 'dns_provider', state: 'enabled' }],
        [catalog[2]!],
      ),
    ).toEqual([])
    expect(pluginProviderEntries(undefined, undefined)).toEqual([])
  })
})

describe('mergeProviderList', () => {
  it('keeps built in entries and order, then appends plugins', () => {
    const merged = mergeProviderList(pluginProviderEntries(plugins, catalog))
    const builtin = merged.slice(0, NODE_PROVIDER_REGISTRY.length)
    expect(builtin.map((m) => m.source)).toEqual(
      NODE_PROVIDER_REGISTRY.map(() => 'builtin'),
    )
    expect(builtin.map((m) => m.entry.id)).toEqual(
      NODE_PROVIDER_REGISTRY.map((e) => e.id),
    )
    expect(
      merged.slice(NODE_PROVIDER_REGISTRY.length).map((m) => m.entry.id),
    ).toEqual(['ovh', 'upcloud', 'scaleway'])
  })

  it('never lets a plugin shadow a built in id', () => {
    const merged = mergeProviderList([
      {
        id: 'hetzner',
        source: 'plugin',
        label: 'x',
        brand: '',
        state: 'available',
      },
    ])
    expect(merged).toHaveLength(NODE_PROVIDER_REGISTRY.length)
  })
})
