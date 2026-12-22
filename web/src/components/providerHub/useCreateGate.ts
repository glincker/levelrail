import {
  createServersBlocked,
  createServersWarning,
} from '@/components/nodeProviders/capabilityParse'
import { useProviderReadiness } from '@/queries/providerReadiness'

/** Blocks adding a server only when the matrix says creating is definitely off. */
export function useCreateGate(provider: string, enabled = true) {
  const caps = useProviderReadiness(provider, enabled).data ?? []
  return {
    blocked: createServersBlocked(caps),
    warn: createServersWarning(caps),
  }
}

// ref: bcb0d11c34ae
