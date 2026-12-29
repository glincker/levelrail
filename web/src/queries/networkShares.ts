// Query-key factory and fetchers for the /network-shares resource
// (internal/api/network_shares.go), following the same shared-
// queryOptions pattern queries/registryCredentials.ts already
// established.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  CreateNetworkShareRequest,
  DiscoverResult,
  NetworkShare,
  UpdateNetworkShareRequest,
} from '../types/networkShare'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const networkShareKeys = {
  all: ['network-shares'] as const,
  list: () => [...networkShareKeys.all, 'list'] as const,
}

// GET /api/v1/network-shares (handleListNetworkShares): no 501 case,
// just lists whatever rows already exist.
export async function fetchNetworkShares(
  signal?: AbortSignal,
): Promise<NetworkShare[]> {
  return (
    (await apiRequest<NetworkShare[] | null>('/api/v1/network-shares', {
      fallbackMessage: 'fetch network shares failed',
      signal,
    })) ?? []
  )
}

export function networkShareListQueryOptions() {
  return queryOptions({
    queryKey: networkShareKeys.list(),
    queryFn: ({ signal }) => fetchNetworkShares(signal),
  })
}

// Non-suspending variant for a volume-attach form that wants the share
// list as a supplementary signal without making an unrelated tree's
// whole Suspense boundary wait on it, the same reasoning
// useRegistryCredentialsOptional already uses.
export function useNetworkSharesOptional() {
  return useQuery(networkShareListQueryOptions())
}

// POST /api/v1/network-shares (handleCreateNetworkShare). 501 means a
// cifs share was submitted without a master key configured on this
// control plane, the same server-configuration-gap case
// createRegistryCredential carries for the identical reason.
export async function createNetworkShare(
  req: CreateNetworkShareRequest,
): Promise<NetworkShare> {
  const res = await fetch('/api/v1/network-shares', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (res.status === 501) {
    throw new ApiError(
      501,
      'CIFS/SMB network shares require a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `create network share failed: ${res.status}`),
    )
  }
  return (await res.json()) as NetworkShare
}

export function useCreateNetworkShare() {
  const queryClient = useQueryClient()
  return useMutation<NetworkShare, ApiError, CreateNetworkShareRequest>({
    mutationFn: createNetworkShare,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: networkShareKeys.list() })
    },
  })
}

// PUT /api/v1/network-shares/{id} (handleUpdateNetworkShare).
export async function updateNetworkShare(
  id: string,
  req: UpdateNetworkShareRequest,
): Promise<NetworkShare> {
  const res = await fetch(`/api/v1/network-shares/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (res.status === 501) {
    throw new ApiError(
      501,
      'CIFS/SMB network shares require a master key to be configured on this control plane.',
    )
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `update network share failed: ${res.status}`),
    )
  }
  return (await res.json()) as NetworkShare
}

export function useUpdateNetworkShare() {
  const queryClient = useQueryClient()
  return useMutation<
    NetworkShare,
    ApiError,
    { id: string; req: UpdateNetworkShareRequest }
  >({
    mutationFn: ({ id, req }) => updateNetworkShare(id, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: networkShareKeys.list() })
    },
  })
}

// DELETE /api/v1/network-shares/{id} (handleDeleteNetworkShare). 204 on
// success, no body to parse.
export async function deleteNetworkShare(id: string): Promise<void> {
  const res = await fetch(`/api/v1/network-shares/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `delete network share failed: ${res.status}`),
  )
}

export function useDeleteNetworkShare() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: deleteNetworkShare,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: networkShareKeys.list() })
    },
  })
}

export interface ShareTestResult {
  // false: only the port answered, the path and sign in were not tried.
  mounted: boolean
}

// POST /api/v1/network-shares/{id}/test: mounts the share on the server and
// removes it again. 204 means only reachability could be checked.
export async function testNetworkShare(id: string): Promise<ShareTestResult> {
  const res = await fetch(
    `/api/v1/network-shares/${encodeURIComponent(id)}/test`,
    { method: 'POST' },
  )
  if (res.status === 204) {
    return { mounted: false }
  }
  if (res.ok) {
    return (await res.json()) as ShareTestResult
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `test network share failed: ${res.status}`),
  )
}

export function useTestNetworkShare() {
  return useMutation<ShareTestResult, ApiError, string>({
    mutationFn: testNetworkShare,
  })
}

// GET reports what a scan would cover, POST runs it (admin only).
async function discoverHosts(
  method: 'GET' | 'POST',
  signal?: AbortSignal,
): Promise<DiscoverResult> {
  return apiRequest<DiscoverResult>('/api/v1/network-shares/discover', {
    method,
    fallbackMessage: 'network scan failed',
    signal,
  })
}

export function useDiscoverPlan() {
  return useQuery({
    queryKey: [...networkShareKeys.all, 'discover-plan'],
    queryFn: ({ signal }) => discoverHosts('GET', signal),
    retry: false,
  })
}

export function useDiscoverHosts() {
  return useMutation({ mutationFn: () => discoverHosts('POST') })
}
