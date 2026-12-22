import { describe, expect, it } from 'vitest'
import { parseCatalogEntry } from './catalog'
import { normalizeNodeProvider, normalizeNodeProviders } from './normalize'

describe('normalizeNodeProvider', () => {
  it('drops plugin mode names the form cannot render', () => {
    const p = normalizeNodeProvider({
      provider: 'alibaba',
      has_token: false,
      methods: ['ram_role', 'access_key'],
      method: 'ram_role',
    })
    expect(p?.methods).toEqual(['access_key'])
    expect(p?.method).toBeUndefined()
    expect(
      normalizeNodeProvider({ provider: 'a', methods: ['plugin'] }),
    ).toMatchObject({
      plugin: true,
      methods: [],
    })
  })

  it('defaults missing lists and skips rows without a provider', () => {
    const rows = normalizeNodeProviders([
      { provider: 'x', accounts: null, methods: null },
      { has_token: true },
      null,
      { provider: 'y', accounts: [{ label: 'no id' }, 7] },
    ])
    expect(rows.map((r) => r.provider)).toEqual(['x', 'y'])
    expect(rows[0]?.accounts).toEqual([])
    expect(rows[0]?.methods).toEqual([])
    expect(rows[1]?.accounts).toEqual([])
  })

  it('returns an empty list for a non array body', () => {
    expect(normalizeNodeProviders(null)).toEqual([])
    expect(normalizeNodeProviders({})).toEqual([])
  })
})

describe('parseCatalogEntry with missing fields', () => {
  const base = { id: 'alibaba', source: 'plugin' }

  it('handles modes with no credential_fields at all', () => {
    const e = parseCatalogEntry({
      ...base,
      credential_modes: [{ id: 'ak', label: 'Access key' }],
    })
    expect(e?.credentialFields).toEqual([])
    expect(e?.credentialModes[0]?.fields).toEqual([])
    expect(e?.credentialModes[0]?.summary).toBe('')
  })

  it('handles null fields, links, scopes and summary', () => {
    const e = parseCatalogEntry({
      ...base,
      credential_fields: null,
      credential_modes: [null, { id: 'm', fields: null }, { label: 'no id' }],
      links: null,
      scopes: null,
      summary: null,
    })
    expect(e?.credentialModes.map((m) => m.id)).toEqual(['m'])
    expect(e?.links).toEqual({ docsHome: '', consoleHome: '' })
    expect(e?.scopes).toEqual([])
    expect(e?.summary).toBe('')
  })

  it('keeps bare entries usable', () => {
    const e = parseCatalogEntry(base)
    expect(e?.credentialModes).toEqual([])
    expect(e?.egressHosts).toEqual([])
    expect(e?.abilities).toEqual([])
  })
})
