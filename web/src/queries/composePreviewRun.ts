// On-demand POST /api/v1/compose/preview: the canvas previews when the
// operator asks, unlike useComposePreview which follows a live textarea.

import { ApiError, readErrorMessage } from '../lib/apiError'
import type { ComposePreview } from '../types/compose'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export async function runComposePreview(body: string): Promise<ComposePreview> {
  const res = await fetch('/api/v1/compose/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'text/yaml' },
    body,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `preview compose failed: ${res.status}`),
    )
  }
  return (await res.json()) as ComposePreview
}

export function useRunComposePreview() {
  return useApiMutation({
    meta: { errorToast: false },
    // Pasted YAML may hold secrets, so the cache must not keep it.
    gcTime: 0,
    fn: runComposePreview,
    invalidate: [],
  })
}

// ref: b2e85f324414

export interface CreateComposeStackInput {
  name: string
  composeYaml: string
  projectId: string
}

// create_only keeps a paste from replacing a stack that already has this name,
// and project_id applies the project's policy and quota gates at create time.
export async function createComposeStack({
  name,
  composeYaml,
  projectId,
}: CreateComposeStackInput): Promise<{ services: { name: string }[] }> {
  const query = new URLSearchParams({
    create_only: 'true',
    project_id: projectId,
  })
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/compose?${query.toString()}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'text/yaml' },
      body: composeYaml,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `create compose stack failed: ${res.status}`),
    )
  }
  return (await res.json()) as { services: { name: string }[] }
}

export function useCreateComposeStack() {
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    fn: createComposeStack,
    invalidate: [appKeys.all],
  })
}
