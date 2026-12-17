// Builds throwaway certificates and keys in memory so no key text is ever committed.
import { generateKeyPairSync, sign, type KeyObject } from 'node:crypto'
import { derToPem } from './certImportParse'

const cat = (...p: Uint8Array[]) => Buffer.concat(p)
function der(tag: number, ...body: Uint8Array[]): Buffer {
  const b = cat(...body)
  const len =
    b.length < 0x80
      ? Buffer.from([b.length])
      : b.length < 0x100
        ? Buffer.from([0x81, b.length])
        : Buffer.from([0x82, b.length >> 8, b.length & 0xff])
  return cat(Buffer.from([tag]), len, b)
}
const seq = (...p: Uint8Array[]) => der(0x30, ...p)
const oid = (dotted: string): Buffer => {
  const n = dotted.split('.').map(Number)
  const out = [(n[0] ?? 0) * 40 + (n[1] ?? 0)]
  for (const v of n.slice(2)) {
    const chunk = [v & 0x7f]
    for (let r = v >> 7; r > 0; r >>= 7) chunk.unshift((r & 0x7f) | 0x80)
    out.push(...chunk)
  }
  return der(0x06, Buffer.from(out))
}
const name = (cn: string) =>
  seq(der(0x31, seq(oid('2.5.4.3'), der(0x0c, Buffer.from(cn)))))

interface Party {
  cn: string
  pub: KeyObject
  priv: KeyObject
}

function cert(subject: Party, issuer: Party, sans: string[]): Buffer {
  const sigAlg = seq(oid('1.2.840.10045.4.3.2'))
  const exts = sans.length
    ? [
        seq(
          oid('2.5.29.17'),
          der(0x04, seq(...sans.map((s) => der(0x82, Buffer.from(s))))),
        ),
      ]
    : []
  const tbs = seq(
    der(0xa0, der(0x02, Buffer.from([2]))),
    der(0x02, Buffer.from([1])),
    sigAlg,
    name(issuer.cn),
    seq(
      der(0x17, Buffer.from('250101000000Z')),
      der(0x18, Buffer.from('20900101000000Z')),
    ),
    name(subject.cn),
    subject.pub.export({ type: 'spki', format: 'der' }),
    ...(exts.length ? [der(0xa3, seq(...exts))] : []),
  )
  const sig = sign('sha256', tbs, issuer.priv)
  return seq(tbs, sigAlg, der(0x03, Buffer.from([0]), sig))
}

const ec = (cn: string): Party => {
  const k = generateKeyPairSync('ec', { namedCurve: 'P-256' })
  return { cn, pub: k.publicKey, priv: k.privateKey }
}

export function makeFixtures() {
  const root = ec('Test Root')
  const mid = ec('Test Intermediate')
  const a = ec('a.lab.test')
  const rsa = generateKeyPairSync('rsa', { modulusLength: 2048 })
  const b: Party = {
    cn: 'b.lab.test',
    pub: rsa.publicKey,
    priv: rsa.privateKey,
  }
  const z = ec('unused')
  const rootDer = cert(root, root, [])
  const midDer = cert(mid, root, [])
  const aDer = cert(a, mid, ['a.lab.test', '*.a.lab.test'])
  const bDer = cert(b, mid, ['b.lab.test'])
  const bundle = seq(
    oid('1.2.840.113549.1.7.2'),
    der(
      0xa0,
      seq(
        der(0x02, Buffer.from([1])),
        der(0x31),
        seq(oid('1.2.840.113549.1.7.1')),
        der(0xa0, midDer, rootDer),
        der(0x31),
      ),
    ),
  )
  const pem = (d: Buffer) => derToPem(d)
  return {
    r: pem(rootDer),
    i: pem(midDer),
    a: pem(aDer),
    b: pem(bDer),
    aKey: a.priv.export({ type: 'pkcs8', format: 'pem' }).toString(),
    bKey: rsa.privateKey.export({ type: 'pkcs1', format: 'pem' }).toString(),
    zKey: z.priv.export({ type: 'sec1', format: 'pem' }).toString(),
    aDer: new Uint8Array(aDer),
    bundleDer: new Uint8Array(bundle),
  }
}
