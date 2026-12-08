import { apiRequest } from '../lib/apiRequest'
import { connectionProfileKeys } from './connectionProfiles'
import { useApiMutation } from './useApiMutation'

export interface ReleaseInput {
  nodeId: string
  toKeyId: string
  confirm: string
}

export interface ReleaseResult {
  record: Record<string, unknown>
  expires_at: string
  warnings?: string[]
}

export interface ClaimInput {
  profileId: string
  record?: Record<string, unknown>
  force?: boolean
  /** Confirms a force claim over a profile another instance holds. */
  acknowledgeOtherHolder?: boolean
  nodeName?: string
  hostKey?: string
}

export interface ClaimResult {
  status: string
  warnings?: string[]
  result?: { host_keys?: { type: string; fingerprint: string }[] }
}

export function useReleaseNode() {
  return useApiMutation<ReleaseResult, ReleaseInput>({
    fn: ({ nodeId, toKeyId, confirm }) =>
      apiRequest<ReleaseResult>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/release`,
        {
          method: 'POST',
          body: { to_key_id: toKeyId, confirm },
          fallbackMessage: 'release node failed',
        },
      ),
    invalidate: [['nodes'], connectionProfileKeys.all],
  })
}

export function useClaimProfile() {
  return useApiMutation<ClaimResult, ClaimInput>({
    fn: ({
      profileId,
      record,
      force,
      acknowledgeOtherHolder,
      nodeName,
      hostKey,
    }) =>
      apiRequest<ClaimResult>(
        `/api/v1/connection-profiles/${encodeURIComponent(profileId)}/claim`,
        {
          method: 'POST',
          body: {
            record,
            force,
            acknowledge_other_holder: acknowledgeOtherHolder,
            node_name: nodeName,
            host_key: hostKey,
          },
          fallbackMessage: 'claim node failed',
        },
      ),
    invalidate: [['nodes'], connectionProfileKeys.all],
  })
}

// ref: e25fe3d3b71d
