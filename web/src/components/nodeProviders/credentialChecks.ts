import type { CredentialField } from '@/lib/nodeProviders/catalog'
import type { NodeProviderTestResult } from '@/types/nodeProvision'

export type FieldHint = 'spaces' | 'trimmed' | 'looksSecret' | 'looksId'

const KEY_ID_NAME = /(key_?id|access_key$|client_id|^id$)/i
const KEY_ID_PREFIX = /^(LTAI|AKID|AKIA|AKLT|ASIA)[A-Za-z0-9]{8,}$/

// Catches obvious paste mistakes before a round trip; never blocks, only hints.
export function fieldHint(f: CredentialField, raw: string): FieldHint | null {
  const v = raw.trim()
  if (v === '') return null
  if (/\s/.test(v)) return 'spaces'
  if (v !== raw) return 'trimmed'
  if (!f.secret && KEY_ID_NAME.test(f.name) && v.length > 40)
    return 'looksSecret'
  if (f.secret && KEY_ID_PREFIX.test(v) && v.length < 32) return 'looksId'
  return null
}

export function trimValues(values: Record<string, string>) {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(values)) {
    const t = v.trim()
    if (t !== '') out[k] = t
  }
  return out
}

export function requiredFilled(
  fields: CredentialField[],
  values: Record<string, string>,
): boolean {
  return fields.every(
    (f) => !f.required || (values[f.name] ?? '').trim() !== '',
  )
}

export type FailureKind =
  'mainAccount' | 'permission' | 'badKey' | 'network' | 'other'

export interface TestOutcome {
  ok: boolean
  message: string
  needs?: string
  capabilities?: unknown
}

export function outcomeOf(r: NodeProviderTestResult): TestOutcome {
  return {
    ok: r.ok,
    message: r.message,
    needs: r.code === 'provider_scope_missing' ? r.needs : undefined,
    capabilities: r.capability_matrix,
  }
}

// Maps the server's plain language message to one fix hint; unknown text gets no hint.
export function classifyFailure(o: TestOutcome): FailureKind {
  const m = o.message.toLowerCase()
  if (/main account|root account|master account|primary account/.test(m))
    return 'mainAccount'
  if (o.needs) return 'permission'
  if (
    /could not complete|timeout|timed out|network|unreachable|dial|no such host|connection/.test(
      m,
    )
  )
    return 'network'
  if (/permission|forbidden|not authorized|accessdenied|lacks/.test(m))
    return 'permission'
  if (
    /invalid|incorrect|signature|refused|unauthor|401|expired|not found/.test(m)
  )
    return 'badKey'
  return 'other'
}

// The plugin's detail follows "Connected: "; the generic built in sentence carries no identity.
export function identityOf(message: string): string {
  const rest = message.replace(/^Connected:\s*/, '').trim()
  return rest === '' || /^the provider accepted/i.test(rest) ? '' : rest
}

// ref: 64621989bff1
