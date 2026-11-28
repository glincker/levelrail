import type {
  EnvContractRule,
  EnvContractViolation,
  EnvContractViolationKind,
} from '../queries/envContract'

export const CONTRACT_FORMATS = [
  'nonempty',
  'url',
  'port',
  'int',
  'bool',
  'enum',
] as const

const KEY_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/
const KINDS: string[] = [
  'missing',
  'empty',
  'malformed',
  'not_secret_but_sensitive',
]

// Same key rule the add-variable form applies.
export function isValidContractKey(key: string): boolean {
  return KEY_PATTERN.test(key.trim())
}

export function formatName(format: string): string {
  return format.split(':', 1)[0] ?? ''
}

export function formatEnumOptions(format: string): string {
  const i = format.indexOf(':')
  return i < 0 ? '' : format.slice(i + 1).trim()
}

export function buildFormat(name: string, options: string): string {
  if (name !== 'enum') return name
  const list = options
    .split(',')
    .map((o) => o.trim())
    .filter(Boolean)
  return `enum:${list.join(',')}`
}

export type RuleProblem = 'key' | 'duplicate' | 'enum'

/** Returns the first problem per draft row index; rows without one are absent. */
export function ruleProblems(
  rules: EnvContractRule[],
): Map<number, RuleProblem> {
  const out = new Map<number, RuleProblem>()
  const seen = new Set<string>()
  rules.forEach((r, i) => {
    const key = r.key.trim()
    if (!isValidContractKey(key)) out.set(i, 'key')
    else if (seen.has(key)) out.set(i, 'duplicate')
    else if (
      formatName(r.format) === 'enum' &&
      formatEnumOptions(r.format) === ''
    )
      out.set(i, 'enum')
    seen.add(key)
  })
  return out
}

export function isViolationKind(k: string): k is EnvContractViolationKind {
  return KINDS.includes(k)
}

const BLOCK_PREFIX =
  'env contract not met, deploy stopped before any container changed: '

/** Reads key names and reasons out of a blocked deploy's message; null when it is not one. */
export function parseBlockedViolations(
  message: string | undefined | null,
): EnvContractViolation[] | null {
  if (!message) return null
  const at = message.indexOf(BLOCK_PREFIX)
  if (at < 0) return null
  const body = message.slice(at + BLOCK_PREFIX.length)
  const out: EnvContractViolation[] = []
  const re = /([A-Za-z_][A-Za-z0-9_.-]*) \(([a-z_]+): (.*?)\)(?:; |$)/g
  for (let m = re.exec(body); m; m = re.exec(body)) {
    const [, key = '', kind = '', reason = ''] = m
    if (isViolationKind(kind)) out.push({ key, kind, reason })
  }
  return out
}

/** A short signature of the env shape, so the check refetches after a change. */
export function envSignature(parts: unknown[]): string {
  const text = JSON.stringify(parts)
  let h = 5381
  for (let i = 0; i < text.length; i++) {
    h = ((h << 5) + h + text.charCodeAt(i)) | 0
  }
  return String(h >>> 0)
}
