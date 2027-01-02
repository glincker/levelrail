import { readTextFile, type ReadTextFailure } from '../../lib/readTextFile'

export type CertSlot = 'cert' | 'key' | 'chain'
export type CertValues = Partial<Record<CertSlot, string>>

const PEM_BLOCK =
  /-----BEGIN (?:TRUSTED )?CERTIFICATE-----([A-Za-z0-9+/=\s]+)-----END/g

const isCertPem = (text: string) =>
  /-----BEGIN (?:TRUSTED )?CERTIFICATE-----/.test(text)

const CERT_PEM =
  /-----BEGIN ((?:TRUSTED )?CERTIFICATE)-----[\s\S]*?-----END \1-----/g
const KEY_PEM = /-----BEGIN ([A-Z ]*PRIVATE KEY)-----[\s\S]*?-----END \1-----/g

// One file may hold the certificate and its key; each goes to its own slot.
function partsOf(text: string): string[] {
  const certs = text.match(CERT_PEM)
  const keys = text.match(KEY_PEM)
  if (!certs || !keys) return [text]
  return [certs, keys].map((blocks) => `${blocks.join('\n')}\n`)
}

// Anything that is not PEM (DER, PFX) goes to the certificate slot so the
// server check returns its convert message.
function slotOf(text: string, taken: CertValues): CertSlot {
  if (/-----BEGIN [A-Z ]*PRIVATE KEY-----/.test(text)) return 'key'
  if (isCertPem(text) && isCertPem(taken.cert ?? '')) return 'chain'
  return 'cert'
}

export interface CertReadFailure {
  name: string
  reason: Exclude<ReadTextFailure, 'binary'>
}

/**
 * Sorts dropped files into slots. `current` holds only the slots worth keeping,
 * so a bad or non PEM certificate is replaced instead of pushing the next one to the chain.
 */
export async function sortCertFiles(
  files: readonly File[],
  current: CertValues,
): Promise<{
  values: CertValues
  names: CertValues
  failed: CertReadFailure[]
}> {
  const taken: CertValues = {
    cert: isCertPem(current.cert ?? '') ? current.cert : undefined,
  }
  const values: CertValues = {}
  const names: CertValues = {}
  const failed: CertReadFailure[] = []
  for (const file of files) {
    const result = await readTextFile(file)
    if (!result.ok && result.reason !== 'binary') {
      failed.push({ name: file.name, reason: result.reason })
      continue
    }
    // Binary DER or PFX still goes through, for the server's convert message.
    const content = result.ok ? result.text : await file.text()
    for (const text of partsOf(content)) {
      const slot = slotOf(text, taken)
      if (slot === 'cert' && !isCertPem(text) && isCertPem(taken.cert ?? '')) {
        continue
      }
      // Extra intermediates append to the chain instead of replacing it.
      const append = slot === 'chain' && values.chain !== undefined
      const value = append ? `${values.chain ?? ''}\n${text}` : text
      values[slot] = value
      taken[slot] = value
      names[slot] = append ? `${names[slot] ?? ''}, ${file.name}` : file.name
    }
  }
  return { values, names, failed }
}

interface Tlv {
  tag: number
  start: number
  body: number
  end: number
}

function tlv(der: string, at: number): Tlv {
  let len = der.charCodeAt(at + 1)
  let body = at + 2
  if (len > 0x7f) {
    const count = len & 0x7f
    len = 0
    for (let i = 0; i < count; i++) len = len * 256 + der.charCodeAt(body + i)
    body += count
  }
  return { tag: der.charCodeAt(at), start: at, body, end: body + len }
}

// Issuer equals subject, read straight from the DER.
function isSelfIssued(der: string): boolean {
  const tbs = tlv(der, tlv(der, 0).body)
  let field = tlv(der, tbs.body)
  if (field.tag === 0xa0) field = tlv(der, field.end)
  const sigAlg = tlv(der, field.end)
  const issuer = tlv(der, sigAlg.end)
  const validity = tlv(der, issuer.end)
  const subject = tlv(der, validity.end)
  return (
    der.slice(issuer.start, issuer.end) ===
    der.slice(subject.start, subject.end)
  )
}

/** True when several certificates were given and one of them is a self signed root. */
export function hasSelfSignedRoot(pem: string): boolean {
  const blocks = [...pem.matchAll(PEM_BLOCK)].map((m) => m[1] ?? '')
  if (blocks.length < 2) return false
  return blocks.some((block) => {
    try {
      const der = atob(block.replace(/\s+/g, ''))
      return isSelfIssued(der)
    } catch {
      return false
    }
  })
}

// ref: ca29ce0349f8
