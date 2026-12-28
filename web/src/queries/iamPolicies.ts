// Query-key factory and fetchers for /api/v1/iam/policies
// (the IAM policy engine's HTTP surface, already shipped with a CLI at
// levelrail-cli iam policies create/list/get/update/delete/attach/detach/
// attachments but no dashboard UI until this file). Session-cookie
// authenticated like every other settings page, mirrors queries/tokens.ts
// and queries/deviceAuth.ts's shared conventions: one queryOptions() per
// resource, useSuspenseQuery for the list, useMutation + invalidate for
// writes.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export type PrincipalType = 'user' | 'token'

export interface PolicyDocument {
  Statement: {
    Effect: 'Allow' | 'Deny'
    Action: string[]
    Resource: string[]
  }[]
}

export interface PolicyResource {
  id: string
  name: string
  description: string
  document: PolicyDocument
  created_at: string
  updated_at: string
}

export interface PolicyAttachment {
  id: string
  policy_id: string
  principal_type: PrincipalType
  principal_id: string
  created_at: string
}

export interface PolicyWriteRequest {
  name: string
  description: string
  document: PolicyDocument
}

export const iamPolicyKeys = {
  all: ['iam-policies'] as const,
  list: () => [...iamPolicyKeys.all, 'list'] as const,
  attachments: (policyId: string) =>
    [...iamPolicyKeys.all, 'attachments', policyId] as const,
}

export async function fetchPolicies(
  signal?: AbortSignal,
): Promise<PolicyResource[]> {
  return (
    (await apiRequest<PolicyResource[] | null>('/api/v1/iam/policies', {
      fallbackMessage: 'fetch policies failed',
      signal,
    })) ?? []
  )
}

export function policyListQueryOptions() {
  return queryOptions({
    queryKey: iamPolicyKeys.list(),
    queryFn: ({ signal }) => fetchPolicies(signal),
  })
}

export function usePolicies() {
  return useSuspenseQuery(policyListQueryOptions())
}

export async function createPolicy(
  req: PolicyWriteRequest,
): Promise<PolicyResource> {
  return apiRequest<PolicyResource>('/api/v1/iam/policies', {
    method: 'POST',
    body: req,
    fallbackMessage: 'create policy failed',
  })
}

export function useCreatePolicy() {
  const queryClient = useQueryClient()
  return useMutation<PolicyResource, ApiError, PolicyWriteRequest>({
    mutationFn: createPolicy,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: iamPolicyKeys.list() })
    },
  })
}

export async function updatePolicy(
  id: string,
  req: PolicyWriteRequest,
): Promise<PolicyResource> {
  return apiRequest<PolicyResource>(
    `/api/v1/iam/policies/${encodeURIComponent(id)}`,
    { method: 'PUT', body: req, fallbackMessage: 'update policy failed' },
  )
}

export function useUpdatePolicy() {
  const queryClient = useQueryClient()
  return useMutation<
    PolicyResource,
    ApiError,
    { id: string; req: PolicyWriteRequest }
  >({
    mutationFn: ({ id, req }) => updatePolicy(id, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: iamPolicyKeys.list() })
    },
  })
}

export async function deletePolicy(id: string): Promise<void> {
  const res = await fetch(`/api/v1/iam/policies/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete policy failed: ${res.status}`),
    )
  }
}

export function useDeletePolicy() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: deletePolicy,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: iamPolicyKeys.list() })
    },
  })
}

export async function fetchPolicyAttachments(
  policyId: string,
  signal?: AbortSignal,
): Promise<PolicyAttachment[]> {
  return (
    (await apiRequest<PolicyAttachment[] | null>(
      `/api/v1/iam/policies/${encodeURIComponent(policyId)}/attachments`,
      { fallbackMessage: 'fetch attachments failed', signal },
    )) ?? []
  )
}

export function policyAttachmentsQueryOptions(policyId: string) {
  return queryOptions({
    queryKey: iamPolicyKeys.attachments(policyId),
    queryFn: ({ signal }) => fetchPolicyAttachments(policyId, signal),
    enabled: policyId.length > 0,
  })
}

export function usePolicyAttachments(policyId: string) {
  return useSuspenseQuery(policyAttachmentsQueryOptions(policyId))
}

export interface AttachPrincipalRequest {
  policyId: string
  principal_type: PrincipalType
  principal_id: string
}

export async function attachPrincipal(
  req: AttachPrincipalRequest,
): Promise<void> {
  const res = await fetch(
    `/api/v1/iam/policies/${encodeURIComponent(req.policyId)}/attachments`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        principal_type: req.principal_type,
        principal_id: req.principal_id,
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `attach principal failed: ${res.status}`),
    )
  }
}

export function useAttachPrincipal() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, AttachPrincipalRequest>({
    mutationFn: attachPrincipal,
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({
        queryKey: iamPolicyKeys.attachments(variables.policyId),
      })
    },
  })
}

export interface DetachPrincipalRequest {
  policyId: string
  principal_type: PrincipalType
  principal_id: string
}

export async function detachPrincipal(
  req: DetachPrincipalRequest,
): Promise<void> {
  const res = await fetch(
    `/api/v1/iam/policies/${encodeURIComponent(req.policyId)}/attachments/${encodeURIComponent(req.principal_type)}/${encodeURIComponent(req.principal_id)}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `detach principal failed: ${res.status}`),
    )
  }
}

export function useDetachPrincipal() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, DetachPrincipalRequest>({
    mutationFn: detachPrincipal,
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({
        queryKey: iamPolicyKeys.attachments(variables.policyId),
      })
    },
  })
}
