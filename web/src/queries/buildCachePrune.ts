// POST /api/v1/builds/cache/prune with an explicit idle age; without apply it
// only previews what would be freed.
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
import type { BuildCachePrune } from './buildCenter'

export interface NodeCachePruneArgs {
  hours: number
  apply: boolean
}

export function useNodeCachePrune(node: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async ({
      hours,
      apply,
    }: NodeCachePruneArgs): Promise<BuildCachePrune> => {
      return apiRequest<BuildCachePrune>('/api/v1/builds/cache/prune', {
        method: 'POST',
        body: { node, older_than_hours: hours, apply },
        fallbackMessage: 'prune build cache failed',
      })
    },
    invalidate: (vars) => (vars.apply ? [['builds']] : []),
  })
}
