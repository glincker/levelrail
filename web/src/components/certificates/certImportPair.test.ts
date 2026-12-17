import { describe, expect, it } from 'vitest'
import { pairCertFiles } from './certImportPair'
import { parseCertBytes } from './certImportParse'
import {
  A_DER_B64,
  A_KEY,
  A_PEM,
  B_KEY,
  B_PEM,
  BUNDLE_P7B_B64,
  I_PEM,
  R_PEM,
  Z_SEC1,
} from './certImportFixtures'

const enc = new TextEncoder()
const text = (name: string, body: string) =>
  parseCertBytes(name, enc.encode(body))
const der = (name: string, b64: string) =>
  parseCertBytes(
    name,
    Uint8Array.from(atob(b64), (c) => c.charCodeAt(0)),
  )

describe('pairCertFiles', () => {
  it('pairs shuffled keys with leaves and attaches the chain', () => {
    const out = pairCertFiles([
      text('b.key', B_KEY),
      text('i.pem', I_PEM),
      text('a.key', A_KEY),
      text('b.pem', B_PEM),
      text('a-full.pem', A_PEM + R_PEM),
    ])
    expect(out.proposals.map((p) => p.name)).toEqual([
      'a.lab.test',
      'b.lab.test',
    ])
    for (const p of out.proposals) {
      expect(p.keyMatched).toBe(true)
      expect(p.chainComplete).toBe(true)
      expect(p.chain).toContain('BEGIN CERTIFICATE')
    }
    expect(out.proposals[0]?.names).toEqual(['a.lab.test', '*.a.lab.test'])
    expect(out.proposals[0]?.key).toContain('PRIVATE KEY')
    expect(out.loneKeys).toEqual([])
  })

  it('flags a lone key and never attaches it to a certificate', () => {
    const out = pairCertFiles([text('a.pem', A_PEM), text('z.key', Z_SEC1)])
    expect(out.loneKeys).toHaveLength(1)
    expect(out.proposals[0]?.keyMatched).toBe(false)
    expect(out.proposals[0]?.key).toBe('')
    expect(out.proposals[0]?.hints).toContain('noKey')
    expect(out.proposals[0]?.hints).toContain('noIssuer')
  })

  it('reads DER and PKCS#7 next to PEM without duplicating a certificate', () => {
    const out = pairCertFiles([
      der('a.der', A_DER_B64),
      text('a.pem', A_PEM),
      der('chain.p7b', BUNDLE_P7B_B64),
      text('a.key', A_KEY),
    ])
    expect(out.proposals).toHaveLength(1)
    expect(out.proposals[0]?.keyMatched).toBe(true)
    expect(out.proposals[0]?.chainComplete).toBe(true)
  })

  it('reports unreadable files', () => {
    const out = pairCertFiles([text('x.txt', 'hello')])
    expect(out.proposals).toHaveLength(0)
    expect(out.problems[0]?.file).toBe('x.txt')
  })
})
