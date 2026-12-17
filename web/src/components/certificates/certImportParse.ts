// Browser side reading of certificates and keys. Keys never leave this module's results except as the original text.
export interface ParsedCert {
  der: Uint8Array
  pem: string
  id: string
  subject: string
  issuer: string
  cn: string
  sans: string[]
  notAfter: string
  keyId: string
  selfIssued: boolean
}

export interface ParsedKey {
  pem: string
  keyId: string
}

export interface ParsedFile {
  name: string
  certs: ParsedCert[]
  keys: ParsedKey[]
  /** Reasons a file or a block inside it could not be used. */
  problems: ProblemCode[]
}

export type ProblemCode = 'encrypted' | 'unsupported' | 'unreadable' | 'empty'

interface Tlv {
  tag: number
  start: number
  body: number
  end: number
}

class DerError extends Error {}

function read(b: Uint8Array, at: number): Tlv {
  if (at + 2 > b.length) throw new DerError('short')
  let len = b[at + 1] ?? 0
  let body = at + 2
  if (len > 0x7f) {
    const count = len & 0x7f
    if (count === 0 || count > 4) throw new DerError('length')
    len = 0
    for (let i = 0; i < count; i++) len = len * 256 + (b[body + i] ?? 0)
    body += count
  }
  const end = body + len
  if (end > b.length) throw new DerError('overrun')
  return { tag: b[at] ?? 0, start: at, body, end }
}

function children(b: Uint8Array, t: Tlv): Tlv[] {
  const out: Tlv[] = []
  for (let at = t.body; at < t.end;) {
    const c = read(b, at)
    out.push(c)
    at = c.end
  }
  return out
}

const raw = (b: Uint8Array, t: Tlv) => b.subarray(t.start, t.end)
const content = (b: Uint8Array, t: Tlv) => b.subarray(t.body, t.end)

function hex(b: Uint8Array): string {
  let s = ''
  for (const v of b) s += v.toString(16).padStart(2, '0')
  return s
}

function stripZeros(b: Uint8Array): Uint8Array {
  let i = 0
  while (i < b.length - 1 && b[i] === 0) i++
  return b.subarray(i)
}

const OID_CN = '550403'
const OID_SAN = '551d11'
const OID_RSA = '2a864886f70d010101'
const OID_EC = '2a8648ce3d0201'

const text = new TextDecoder()

function toBase64(b: Uint8Array): string {
  let s = ''
  for (const v of b) s += String.fromCharCode(v)
  return btoa(s)
}

function fromBase64(s: string): Uint8Array {
  const bin = atob(s.replace(/\s+/g, ''))
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export function derToPem(der: Uint8Array, label = 'CERTIFICATE'): string {
  const lines = toBase64(der).match(/.{1,64}/g) ?? []
  return `-----BEGIN ${label}-----\n${lines.join('\n')}\n-----END ${label}-----\n`
}

/** Key identity: RSA modulus or EC point, so a cert and its key compare equal. */
function rsaId(b: Uint8Array, seq: Tlv): string {
  const parts = children(b, seq)
  // PKCS1 private keys carry nine integers led by a version; public ones are n then e.
  const n = parts.length >= 9 ? parts[1] : parts[0]
  if (!n) throw new DerError('rsa')
  return `rsa:${hex(stripZeros(content(b, n)))}`
}

function parseSpki(b: Uint8Array, spki: Tlv): string {
  const [alg, bits] = children(b, spki)
  const algOid = alg ? children(b, alg)[0] : undefined
  if (!alg || !bits || !algOid) throw new DerError('spki')
  const oid = hex(content(b, algOid))
  const key = content(b, bits).subarray(1)
  if (oid === OID_RSA) return rsaId(key, read(key, 0))
  return `${oid}:${hex(key)}`
}

function str(b: Uint8Array, t: Tlv): string {
  return text.decode(content(b, t))
}

function nameCN(b: Uint8Array, name: Tlv): string {
  for (const rdn of children(b, name)) {
    for (const atv of children(b, rdn)) {
      const [oid, val] = children(b, atv)
      if (oid && val && hex(content(b, oid)) === OID_CN) return str(b, val)
    }
  }
  return ''
}

function sansOf(b: Uint8Array, exts: Tlv): string[] {
  const out: string[] = []
  const list = children(b, exts)[0]
  for (const ext of list ? children(b, list) : []) {
    const parts = children(b, ext)
    const oid = parts[0]
    const value = parts.at(-1)
    if (!oid || !value || hex(content(b, oid)) !== OID_SAN) continue
    const inner = content(b, value)
    for (const gn of children(inner, read(inner, 0))) {
      if (gn.tag === 0x82) out.push(text.decode(content(inner, gn)))
    }
  }
  return out
}

function parseTime(b: Uint8Array, t: Tlv): string {
  const s = str(b, t)
  const m =
    t.tag === 0x17
      ? /^(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})?Z$/.exec(s)
      : /^(\d{4})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})?Z$/.exec(s)
  if (!m) throw new DerError('time')
  let year = Number(m[1])
  if (t.tag === 0x17) year += year >= 50 ? 1900 : 2000
  return new Date(
    Date.UTC(
      year,
      Number(m[2]) - 1,
      Number(m[3]),
      Number(m[4]),
      Number(m[5]),
      Number(m[6] ?? 0),
    ),
  ).toISOString()
}

export function parseCertDer(der: Uint8Array): ParsedCert {
  const cert = read(der, 0)
  if (cert.tag !== 0x30) throw new DerError('cert')
  const tbs = children(der, children(der, cert)[0] ?? cert)
  let i = 0
  if (tbs[0]?.tag === 0xa0) i = 1
  const issuer = tbs[i + 2]
  const validity = tbs[i + 3]
  const subject = tbs[i + 4]
  const spki = tbs[i + 5]
  const exts = tbs.find((t) => t.tag === 0xa3)
  if (!issuer || !validity || !subject || !spki) throw new DerError('cert')
  const subjectHex = hex(raw(der, subject))
  const issuerHex = hex(raw(der, issuer))
  const sans = exts ? sansOf(der, exts) : []
  const cn = nameCN(der, subject)
  return {
    der,
    pem: derToPem(der),
    id: hex(der),
    subject: subjectHex,
    issuer: issuerHex,
    cn: cn || sans[0] || '',
    sans,
    notAfter: parseTime(der, children(der, validity)[1] ?? validity),
    keyId: parseSpki(der, spki),
    selfIssued: subjectHex === issuerHex,
  }
}

function ecId(b: Uint8Array, seq: Tlv): string {
  const pub = children(b, seq).find((t) => t.tag === 0xa1)
  if (!pub) throw new DerError('ecpub')
  const bits = children(b, pub)[0]
  if (!bits) throw new DerError('ecpub')
  return `${OID_EC}:${hex(content(b, bits).subarray(1))}`
}

/** Identity of a private key from its DER, for PKCS8, PKCS1 and SEC1. */
function keyIdOf(der: Uint8Array, label: string): string {
  const top = read(der, 0)
  if (label === 'RSA PRIVATE KEY') return rsaId(der, top)
  if (label === 'EC PRIVATE KEY') return ecId(der, top)
  const parts = children(der, top)
  const alg = children(der, parts[1] ?? top)[0]
  const inner = parts[2]
  if (!alg || !inner) throw new DerError('pkcs8')
  const body = content(der, inner)
  const oid = hex(content(der, alg))
  if (oid === OID_RSA) return rsaId(body, read(body, 0))
  if (oid === OID_EC) return ecId(body, read(body, 0))
  throw new DerError('algorithm')
}

/** Pulls the certificates out of a PKCS#7 SignedData bundle. */
function certsOfPkcs7(der: Uint8Array): ParsedCert[] {
  const info = read(der, 0)
  const wrap = children(der, info)[1]
  const signed = wrap ? children(der, wrap)[0] : undefined
  const set = signed
    ? children(der, signed).find((t) => t.tag === 0xa0)
    : undefined
  if (!set) throw new DerError('pkcs7')
  return children(der, set).map((c) => parseCertDer(raw(der, c)))
}

const PEM_RE =
  /-----BEGIN ([A-Z0-9 ]+)-----([A-Za-z0-9+/=\s]*?)-----END \1-----/g

function addDer(out: ParsedFile, der: Uint8Array, label: string) {
  try {
    if (label === 'CERTIFICATE' || label === 'TRUSTED CERTIFICATE') {
      out.certs.push(parseCertDer(der))
    } else if (label === 'PKCS7' || label === 'CMS') {
      out.certs.push(...certsOfPkcs7(der))
    } else if (/PRIVATE KEY$/.test(label)) {
      out.keys.push({ pem: derToPem(der, label), keyId: keyIdOf(der, label) })
    }
  } catch (e) {
    out.problems.push(
      e instanceof DerError && e.message === 'algorithm'
        ? 'unsupported'
        : 'unreadable',
    )
  }
}

/** Reads one file's bytes: PEM blocks (many per file) or a single DER object. */
export function parseCertBytes(name: string, bytes: Uint8Array): ParsedFile {
  const out: ParsedFile = { name, certs: [], keys: [], problems: [] }
  const asText = text.decode(bytes)
  if (asText.includes('-----BEGIN ')) {
    for (const m of asText.matchAll(PEM_RE)) {
      const label = m[1] ?? ''
      if (label === 'ENCRYPTED PRIVATE KEY') {
        out.problems.push('encrypted')
        continue
      }
      try {
        addDer(out, fromBase64(m[2] ?? ''), label)
      } catch {
        out.problems.push('unreadable')
      }
    }
    if (/Proc-Type:.*ENCRYPTED/.test(asText)) out.problems.push('encrypted')
  } else {
    // DER: try certificate, then PKCS#7, then PKCS8 key.
    const tries: [string][] = [['CERTIFICATE'], ['PKCS7'], ['PRIVATE KEY']]
    for (const [label] of tries) {
      const probe: ParsedFile = { name, certs: [], keys: [], problems: [] }
      addDer(probe, bytes, label)
      if (probe.certs.length > 0 || probe.keys.length > 0) {
        out.certs.push(...probe.certs)
        out.keys.push(...probe.keys)
        break
      }
    }
    if (out.certs.length === 0 && out.keys.length === 0)
      out.problems.push('unreadable')
  }
  if (
    out.certs.length === 0 &&
    out.keys.length === 0 &&
    out.problems.length === 0
  ) {
    out.problems.push('empty')
  }
  return out
}

// ref: d84e62cf07e7
