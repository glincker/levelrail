import type {
  NodeProviderAccount,
  NodeProviderMethod,
  NodeProviderResource,
  NodeProviderStatus,
} from '../../types/nodeProvision'

export const KNOWN_METHODS: readonly NodeProviderMethod[] = [
  'api_token',
  'access_key',
  'assume_role',
  'ambient',
  'workload_identity_federation',
  'service_account_json',
  'api_key',
  'manual',
]

const STATUSES: readonly NodeProviderStatus[] = [
  'connected',
  'not_connected',
  'test_failed',
]

type Rec = Record<string, unknown>

function isRec(v: unknown): v is Rec {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function str(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

function optStr(v: unknown): string | undefined {
  return typeof v === 'string' ? v : undefined
}

// A plugin may send its own method or mode names; only methods the form can render survive.
export function knownMethod(v: unknown): NodeProviderMethod | undefined {
  return KNOWN_METHODS.find((m) => m === v)
}

function parseAccount(v: unknown): NodeProviderAccount | null {
  if (!isRec(v)) return null
  const id = str(v.id)
  if (!id) return null
  return {
    id,
    label: str(v.label),
    status: str(v.status),
    auth_method: str(v.auth_method),
    region: optStr(v.region),
    needs_relogin: v.needs_relogin === true,
    last_verified_at: optStr(v.last_verified_at),
    managed: v.managed === true,
  }
}

// One bad row never takes the list down: lists default to [], strings to '', unknown methods drop.
export function normalizeNodeProvider(v: unknown): NodeProviderResource | null {
  if (!isRec(v)) return null
  const provider = str(v.provider)
  if (!provider) return null
  const methods = Array.isArray(v.methods)
    ? v.methods
        .map(knownMethod)
        .filter((m): m is NodeProviderMethod => m !== undefined)
    : []
  const status = STATUSES.find((s) => s === v.status)
  return {
    provider,
    has_token: v.has_token === true,
    connected: typeof v.connected === 'boolean' ? v.connected : undefined,
    accounts: (Array.isArray(v.accounts) ? v.accounts : [])
      .map(parseAccount)
      .filter((a): a is NodeProviderAccount => a !== null),
    status,
    methods,
    plugin: Array.isArray(v.methods) && v.methods.includes('plugin'),
    method: knownMethod(v.method),
    label: optStr(v.label),
    location: optStr(v.location),
    notes: optStr(v.notes),
    connected_by: optStr(v.connected_by),
    connected_at: optStr(v.connected_at),
    last_tested_at: optStr(v.last_tested_at),
    last_test_ok:
      typeof v.last_test_ok === 'boolean' ? v.last_test_ok : undefined,
    last_test_detail: optStr(v.last_test_detail),
  }
}

export function normalizeNodeProviders(body: unknown): NodeProviderResource[] {
  if (!Array.isArray(body)) return []
  return body
    .map(normalizeNodeProvider)
    .filter((p): p is NodeProviderResource => p !== null)
}

// ref: 0cb3f5774f4c
