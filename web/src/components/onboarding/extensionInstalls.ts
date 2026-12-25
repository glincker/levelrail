import { useMutationState } from '@tanstack/react-query'
import type { MarketplaceInstallInput } from '../../queries/pluginMarketplace'

export interface ExtensionInstall {
  id: string
  status: 'pending' | 'success' | 'error'
  error?: string
}

// The install hook has no mutation key, so its input tells it apart from other requests.
function isInstall(v: unknown): v is MarketplaceInstallInput {
  return (
    typeof v === 'object' &&
    v !== null &&
    'source_id' in v &&
    'digest' in v &&
    'abilities' in v
  )
}

/** useExtensionInstalls follows every install of this visit, also after the step that started it closed. */
export function useExtensionInstalls(): ExtensionInstall[] {
  const states = useMutationState({
    filters: { predicate: (m) => isInstall(m.state.variables) },
    select: (m) => m.state,
  })
  // A retry is a new request for the same id, and the last one counts.
  const latest = new Map<string, ExtensionInstall>()
  for (const { variables, status, error } of states) {
    if (!isInstall(variables) || status === 'idle') continue
    latest.set(variables.id, {
      id: variables.id,
      status,
      error: error instanceof Error ? error.message : undefined,
    })
  }
  return [...latest.values()]
}

// ref: 0a975e76864a
