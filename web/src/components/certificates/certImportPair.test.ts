import { describe, expect, it } from 'vitest'
import { pairCertFiles } from './certImportPair'
import { parseCertBytes } from './certImportParse'
import { makeFixtures } from './certImportFixtures.test-helpers'

const enc = new TextEncoder()
const text = (name: string, body: string) =>
  parseCertBytes(name, enc.encode(body))
const der = (name: string, bytes: Uint8Array) => parseCertBytes(name, bytes)
const f = makeFixtures()

describe('pairCertFiles', () => {
  it('pairs shuffled keys with leaves and attaches the chain', () => {
    const out = pairCertFiles([
      text('b.key', f.bKey),
      text('i.pem', f.i),
      text('a.key', f.aKey),
      text('b.pem', f.b),
      text('a-full.pem', f.a + f.r),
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
    const out = pairCertFiles([text('a.pem', f.a), text('z.key', f.zKey)])
    expect(out.loneKeys).toHaveLength(1)
    expect(out.proposals[0]?.keyMatched).toBe(false)
    expect(out.proposals[0]?.key).toBe('')
    expect(out.proposals[0]?.hints).toContain('noKey')
    expect(out.proposals[0]?.hints).toContain('noIssuer')
  })

  it('reads DER and PKCS#7 next to PEM without duplicating a certificate', () => {
    const out = pairCertFiles([
      der('a.der', f.aDer),
      text('a.pem', f.a),
      der('chain.p7b', f.bundleDer),
      text('a.key', f.aKey),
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
