// Fetchers and hooks for a preview environment's policy and the fork
// approval action (internal/api/preview_environments_policy_handlers.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { postJSON } from './envProtection'
import type {
  PreviewGateCredentials,
  PreviewGateRotation,
  PreviewPolicy,
  PreviewPolicyUpdate,
} from '../types/previewEnvironment'
import { previewEnvironmentKeys } from './previewEnvironments'

export const previewPolicyKeys = {
  detail: (appName: string) =>
    [...previewEnvironmentKeys.all, 'policy', appName] as const,
}

function policyUrl(appName: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/preview-policy`
}

export async function fetchPreviewPolicy(
  appName: string,
): Promise<PreviewPolicy> {
  const res = await fetch(policyUrl(appName))
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch preview policy failed: ${res.status}`),
    )
  }
  return (await res.json()) as PreviewPolicy
}

export function previewPolicyQueryOptions(appName: string) {
  return queryOptions({
    queryKey: previewPolicyKeys.detail(appName),
    queryFn: () => fetchPreviewPolicy(appName),
  })
}

export function usePreviewPolicy(appName: string) {
  return useQuery(previewPolicyQueryOptions(appName))
}

export function useSetPreviewPolicy(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<PreviewPolicy, ApiError, PreviewPolicyUpdate>({
    mutationFn: async (update) => {
      const res = await fetch(policyUrl(appName), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(update),
      })
      if (res.status === 404) {
        throw new ApiError(
          404,
          'Connect a git source before changing preview policy.',
        )
      }
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `set preview policy failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as PreviewPolicy
    },
    onSuccess: (policy) => {
      queryClient.setQueryData(previewPolicyKeys.detail(appName), policy)
      void queryClient.invalidateQueries({
        queryKey: previewEnvironmentKeys.list(appName),
      })
    },
  })
}

export interface ApprovePreviewArgs {
  prNumber: number
  // The commit the reviewer saw; the server refuses any other.
  headSha: string
  shareSecrets: boolean
}

export function useApprovePreviewEnvironment(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, ApprovePreviewArgs>({
    mutationFn: async ({ prNumber, headSha, shareSecrets }) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/approve`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(
            shareSecrets
              ? { confirm: true, head_sha: headSha, share_secrets: true }
              : { confirm: true, head_sha: headSha },
          ),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `approve preview failed: ${res.status}`),
        )
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: previewEnvironmentKeys.list(appName),
      })
      void queryClient.invalidateQueries({
        queryKey: previewPolicyKeys.detail(appName),
      })
    },
  })
}

function gateUrl(appName: string, action: 'reveal' | 'rotate'): string {
  return `${policyUrl(appName)}/${action}-gate-password`
}

interface RevealWire {
  username?: unknown
  password?: unknown
  hide_after_seconds?: unknown
}

// A plain function, not a mutation: a mutation would keep the password in
// the mutation cache after the row hides it.
export async function revealPreviewGatePassword(
  appName: string,
): Promise<PreviewGateCredentials> {
  const body = await postJSON<RevealWire>(gateUrl(appName, 'reveal'), {})
  return {
    username: typeof body.username === 'string' ? body.username : '',
    password: typeof body.password === 'string' ? body.password : '',
    hideAfterSeconds:
      typeof body.hide_after_seconds === 'number' && body.hide_after_seconds > 0
        ? body.hide_after_seconds
        : 0,
  }
}

interface RotateWire {
  rotated?: unknown
  previews_updated?: unknown
  failed_domains?: unknown
  kept_domains?: unknown
}

function stringList(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((v): v is string => typeof v === 'string')
    : []
}

export function useRotatePreviewGatePassword(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<PreviewGateRotation, ApiError, void>({
    mutationFn: async () => {
      const body = await postJSON<RotateWire>(gateUrl(appName, 'rotate'), {})
      return {
        rotated: body.rotated === true,
        previewsUpdated:
          typeof body.previews_updated === 'number' ? body.previews_updated : 0,
        failedDomains: stringList(body.failed_domains),
        keptDomains: stringList(body.kept_domains),
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: previewPolicyKeys.detail(appName),
      })
    },
  })
}
