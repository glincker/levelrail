import { describe, expect, it } from 'vitest'
import type { CertificateStatus } from '../queries/certificates'
import {
  certBadgesFor,
  certDetailCommands,
  certHubCommands,
  issuerBrandSlug,
  matchesFilter,
  shellArg,
} from './certHub'

const cert = (over: Partial<CertificateStatus>): CertificateStatus => ({
  domain: 'a.example.com',
  not_before: '2026-01-01T00:00:00Z',
  not_after: '2027-01-01T00:00:00Z',
  status: 'healthy',
  source: 'acme',
  ...over,
})

const ids = (row: Parameters<typeof certBadgesFor>[0]) =>
  certBadgesFor(row).map((b) => b.id)

describe('certBadgesFor', () => {
  it('marks a public ACME wildcard from server facts only', () => {
    const row = {
      domain: 'a.example.com',
      appName: 'web',
      cert: cert({ kind: 'letsencrypt', sans: ['*.example.com'] }),
    }
    expect(ids(row)).toEqual(['public', 'wildcard'])
  })

  it('never claims a type the data cannot prove', () => {
    expect(
      ids({
        domain: 'a.example.com',
        appName: 'web',
        cert: cert({ issuer: 'R11' }),
      }),
    ).toEqual([])
  })

  it('flags expired uploads, failures and orphans as at risk', () => {
    const row = {
      domain: 'old.example.com',
      cert: cert({
        status: 'expired',
        source: 'custom',
        acme_failure: {
          error: 'x',
          renewal: true,
          at: '',
          reason: 'r',
          action: 'retry' as never,
        },
      }),
    }
    expect(ids(row)).toEqual(['expired', 'failed', 'own', 'unused'])
    expect(matchesFilter(row, 'risk')).toBe(true)
    expect(matchesFilter(row, 'public')).toBe(false)
  })

  it('does not treat a short lived internal certificate as expiring', () => {
    const row = {
      domain: 'i.local',
      appName: 'web',
      cert: cert({ status: 'expiring_soon', issuer: 'Caddy Local Authority' }),
    }
    expect(ids(row)).toEqual(['internal'])
    expect(matchesFilter(row, 'risk')).toBe(false)
  })
})

describe('issuerBrandSlug', () => {
  it.each([
    ['R11', undefined, 'letsencrypt'],
    ['WR1', undefined, 'google'],
    [
      'CloudFlare Origin SSL Certificate Authority',
      undefined,
      'cloudflareoriginca',
    ],
    ['Sectigo RSA Domain Validation Secure Server CA', undefined, 'sectigo'],
    ['Some Corp Root', undefined, null],
    ['', 'letsencrypt', 'letsencrypt'],
  ])('%s -> %s', (issuer, kind, want) => {
    expect(issuerBrandSlug(issuer, kind)).toBe(want)
  })
})

describe('CLI commands', () => {
  it('quotes wildcard hosts and only offers renew for automatic certificates', () => {
    expect(shellArg('*.example.com')).toBe("'*.example.com'")
    const custom = certDetailCommands('lrail', 'web', '*.example.com', 'custom')
    expect(custom.map((c) => c.id)).toEqual(['tlsGet', 'tlsClear', 'tlsSet'])
    expect(custom[0]?.command).toBe(
      "lrail domains tls-cert get web '*.example.com'",
    )
    expect(
      certDetailCommands('lrail', 'web', 'a.io', 'proxy').map((c) => c.id),
    ).toEqual(['tlsGet'])
  })

  it('uses real subcommands per view', () => {
    expect(certHubCommands('lrail', 'trust').map((c) => c.command)).toEqual([
      'lrail certs trust list',
      'lrail certs trust add --file ca.pem --dry-run',
      'lrail certs trust bundle --out ca-bundle.pem',
    ])
    expect(
      certHubCommands('lrail', 'domains').some((c) => c.id === 'renew'),
    ).toBe(false)
  })
})
