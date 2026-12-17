import type { ParsedCert, ParsedFile, ProblemCode } from './certImportParse'

export type FixHint = 'noKey' | 'noIssuer' | 'expired'

export interface ImportProposal {
  id: string
  name: string
  names: string[]
  notAfter: string
  expired: boolean
  keyMatched: boolean
  chainComplete: boolean
  cert: string
  key: string
  chain: string
  hints: FixHint[]
}

export interface ImportProblem {
  file: string
  code: ProblemCode
}

export interface PairResult {
  proposals: ImportProposal[]
  /** Keys with no certificate in the drop; these are never sent anywhere. */
  loneKeys: string[]
  problems: ImportProblem[]
}

// Walks issuer links from the leaf, stopping at a self issued root or a gap.
function chainOf(
  leaf: ParsedCert,
  pool: ParsedCert[],
): { chain: ParsedCert[]; complete: boolean } {
  const chain: ParsedCert[] = []
  let cur = leaf
  const seen = new Set([leaf.id])
  while (!cur.selfIssued) {
    const next = pool.find((c) => c.subject === cur.issuer && !seen.has(c.id))
    if (!next) break
    seen.add(next.id)
    chain.push(next)
    cur = next
  }
  // A leaf alone cannot be trusted; any attached issuer or a root counts as complete.
  return { chain, complete: leaf.selfIssued || chain.length > 0 }
}

/** Pairs keys to leaves by public key and attaches intermediates by issuer and subject. */
export function pairCertFiles(
  files: readonly ParsedFile[],
  now = Date.now(),
): PairResult {
  const certs = new Map<string, ParsedCert>()
  const keys = new Map<string, string>()
  const problems: ImportProblem[] = []
  for (const f of files) {
    for (const c of f.certs) certs.set(c.id, c)
    for (const k of f.keys) keys.set(k.keyId, k.pem)
    for (const code of f.problems) problems.push({ file: f.name, code })
  }
  const pool = [...certs.values()]
  const issuing = new Set(
    pool.filter((c) => !c.selfIssued).map((c) => c.issuer),
  )
  // Leaves are certificates that issue nothing else here, or are self signed alone.
  const leaves = pool.filter((c) => !issuing.has(c.subject))
  const usedKeys = new Set<string>()
  const proposals = leaves.map((leaf): ImportProposal => {
    const key = keys.get(leaf.keyId)
    if (key) usedKeys.add(leaf.keyId)
    const { chain, complete } = chainOf(leaf, pool)
    const expired = Date.parse(leaf.notAfter) < now
    const hints: FixHint[] = []
    if (!key) hints.push('noKey')
    if (!complete) hints.push('noIssuer')
    if (expired) hints.push('expired')
    return {
      id: leaf.id,
      name: leaf.cn,
      names: leaf.sans.length > 0 ? leaf.sans : leaf.cn ? [leaf.cn] : [],
      notAfter: leaf.notAfter,
      expired,
      keyMatched: key !== undefined,
      chainComplete: complete,
      cert: leaf.pem,
      key: key ?? '',
      chain: chain.map((c) => c.pem).join(''),
      hints,
    }
  })
  const loneKeys = [...keys.keys()].filter((k) => !usedKeys.has(k))
  return {
    proposals: proposals.sort((a, b) => a.name.localeCompare(b.name)),
    loneKeys,
    problems,
  }
}

// ref: 8cc1cb41fdd0
