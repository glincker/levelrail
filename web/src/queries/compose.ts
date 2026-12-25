// Query-key-free mutation for POST /api/v1/apps/{name}/compose
// (internal/api/apps_compose.go's handleDeployCompose): unlike every
// other fetcher in this directory, the request body is a raw
// compose.yaml document, not JSON, so this intentionally does not
// reuse createApp's JSON.stringify pattern.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { AppDetail } from '../types/appDetail'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'

// Mirrors internal/api/apps_compose.go's composeNoticeResult: a compose
// keyword that parsed but doesn't behave the way it would under real
// Docker Compose (restart:, networks:), surfaced instead of silently
// dropped. "note" is informational, "warning" flags a real semantic gap.
export interface ComposeNotice {
  level: 'note' | 'warning'
  message: string
}

// Mirrors internal/api/apps_compose.go's composeDeployResponse: each
// entry in `services` is the same appResource wire shape AppDetail
// already types for every other app read/write endpoint.
export interface ComposeDeployResponse {
  app_id: string
  services: AppDetail[]
  notices?: ComposeNotice[]
  // How a template install handled the first login and mail.
  setup?: {
    service?: string
    held: boolean
    hold_reason?: 'no_primary_domain' | 'opted_out' | 'unknown_login'
    mail_services?: string[]
  }
}

export async function deployCompose(
  name: string,
  composeYaml: string,
  nodeId?: string,
  env?: Record<string, string>,
  templateId?: string,
): Promise<ComposeDeployResponse> {
  const params = new URLSearchParams()
  if (nodeId) params.set('node_id', nodeId)
  // The server closes a fresh template app for setup only when it knows the template.
  if (templateId) params.set('template', templateId)
  const query = params.size > 0 ? `?${params.toString()}` : ''
  // Prompted secrets travel beside the YAML in a JSON envelope, never inside it.
  const hasEnv = env !== undefined && Object.keys(env).length > 0
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/compose${query}`,
    {
      method: 'POST',
      headers: { 'Content-Type': hasEnv ? 'application/json' : 'text/yaml' },
      body: hasEnv
        ? JSON.stringify({ compose_yaml: composeYaml, env })
        : composeYaml,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `deploy compose failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as ComposeDeployResponse
  return { ...body, services: body.services ?? [] }
}

// Writes each returned service straight into its own app detail cache
// entry, the same setQueryData-on-success shape useCreateApp already
// establishes, since every service here is itself a full AppDetail.
export function useDeployCompose() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    // The variables may carry prompted secrets, so the cache must not keep them.
    gcTime: 0,
    mutationFn: ({
      name,
      composeYaml,
      nodeId,
      env,
      templateId,
    }: {
      name: string
      composeYaml: string
      nodeId?: string
      env?: Record<string, string>
      templateId?: string
    }) => deployCompose(name, composeYaml, nodeId, env, templateId),
    onSuccess: (result) => {
      for (const service of result.services) {
        queryClient.setQueryData(appKeys.detail(service.name), service)
      }
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
    },
  })
}
