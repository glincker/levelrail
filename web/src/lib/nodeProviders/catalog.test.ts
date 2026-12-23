import { describe, expect, it } from 'vitest'
import {
  parseInstallJob,
  parseInstallStart,
  parseProviderCatalog,
} from './catalog'

describe('provider catalog parsers', () => {
  it('reads a full installable entry and ignores unknown fields', () => {
    const [e] = parseProviderCatalog([
      {
        id: 'scaleway',
        name: 'Scaleway',
        source: 'installable',
        installed: false,
        logo: 'scaleway',
        size_bytes: 14000000,
        contract_ok: false,
        trust_tier: 'verified',
        publisher: 'Levelrail',
        license: 'Apache-2.0',
        egress_hosts: ['api.scaleway.com'],
        abilities: ['network'],
        credential_fields: [
          { name: 'k', label: 'Key', secret: true, required: true },
        ],
        future_field: { a: 1 },
      },
    ])
    expect(e?.contractOk).toBe(false)
    expect(e?.egressHosts).toEqual(['api.scaleway.com'])
    expect(e?.credentialFields[0]?.secret).toBe(true)
  })

  it('tolerates missing optional fields and null lists', () => {
    const [e] = parseProviderCatalog([
      {
        id: 'x',
        source: 'plugin',
        egress_hosts: null,
        credential_fields: null,
        abilities: null,
      },
    ])
    expect(e).toMatchObject({
      name: 'X',
      installed: true,
      contractOk: true,
      egressHosts: [],
      credentialFields: [],
      sizeBytes: 0,
      trustTier: '',
    })
  })

  it('skips legacy resource rows, junk and a null body', () => {
    expect(
      parseProviderCatalog([{ provider: 'aws', has_token: true }, 3, null]),
    ).toEqual([])
    expect(parseProviderCatalog(null)).toEqual([])
  })

  it('reads job status and start bodies defensively', () => {
    expect(parseInstallStart({ job_id: 'j1', extra: 1 })).toBe('j1')
    expect(parseInstallStart(null)).toBe('')
    expect(parseInstallJob({ status: 'health' })).toEqual({
      status: 'health',
      error: '',
    })
    expect(parseInstallJob({ status: 'failed', error: 'boom' })?.error).toBe(
      'boom',
    )
    expect(parseInstallJob({ status: 'weird' })).toBeNull()
  })
})

describe('provider intro fields', () => {
  it('reads summary, https links and scopes', () => {
    const [e] = parseProviderCatalog([
      {
        id: 'x',
        source: 'plugin',
        summary: 'One line.',
        links: { docs_home: 'https://a.example/d', console_home: 'http://no' },
        scopes: ['a', 3, 'b'],
      },
    ])
    expect(e?.summary).toBe('One line.')
    expect(e?.links).toEqual({
      docsHome: 'https://a.example/d',
      consoleHome: '',
    })
    expect(e?.scopes).toEqual(['a', 'b'])
  })

  it('tolerates missing intro fields', () => {
    const [e] = parseProviderCatalog([{ id: 'x', source: 'builtin' }])
    expect(e?.summary).toBe('')
    expect(e?.links).toEqual({ docsHome: '', consoleHome: '' })
    expect(e?.scopes).toEqual([])
  })
})
