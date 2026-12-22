import type { NodeProviderMethod } from '../types/nodeProvision'
import { nodeProviderEntry } from './nodeProviders/registry'

// Short URL spellings accepted in ?method= so a deep link stays readable.
const ALIASES: Record<string, NodeProviderMethod> = {
  token: 'api_token',
  key: 'access_key',
  role: 'assume_role',
  identity: 'ambient',
  federation: 'workload_identity_federation',
  wif: 'workload_identity_federation',
  json: 'service_account_json',
}

const ALL: readonly NodeProviderMethod[] = [
  'api_token',
  'access_key',
  'assume_role',
  'ambient',
  'workload_identity_federation',
  'service_account_json',
  'api_key',
  'manual',
]

// Methods shown when the API did not send a list (older control plane).
export function supportedMethods(
  provider: string,
  fromApi: NodeProviderMethod[] | undefined,
): NodeProviderMethod[] {
  const listed = (fromApi ?? []).filter((m) => ALL.includes(m))
  if (listed.length > 0) return listed
  const known = nodeProviderEntry(provider)
  return known ? [...known.methods] : ['api_token']
}

// Picks the method for the dialog: the URL value (or its alias) when the
// provider supports it, else the stored one, else the first supported.
export function resolveMethod(
  raw: string | undefined,
  supported: NodeProviderMethod[],
  stored?: NodeProviderMethod,
): NodeProviderMethod {
  const candidate = raw ? (ALIASES[raw] ?? raw) : undefined
  const match = ALL.find((m) => m === candidate)
  if (match && supported.includes(match)) return match
  if (stored && supported.includes(stored)) return stored
  return supported[0] ?? 'api_token'
}
