import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's nodeProfileResult.
export interface NodeProfileResult {
  fingerprint: string
  targets: {
    node_id: string
    name: string
    applied?: boolean
    error?: string
    changes: {
      section: string
      name: string
      before: string
      after: string
      skipped?: string
    }[]
  }[]
}

export function useNodeProfileCopy(sourceId: string) {
  return useApiMutation({
    fn: (body: { targets: string[]; fingerprint?: string }) =>
      apiRequest<NodeProfileResult>(
        `/api/v1/nodes/${encodeURIComponent(sourceId)}/profile/${body.fingerprint ? 'apply' : 'preview'}`,
        { method: 'POST', body, fallbackMessage: 'copy settings failed' },
      ),
    // A preview changes nothing, so only an apply refetches server settings.
    invalidate: (body) =>
      body.fingerprint ? [['node'], ['nodes'], ['patch-safety']] : [],
  })
}

// ref: 14b1e3e12215
