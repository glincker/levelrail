import { throwIfHeld } from '../lib/heldAction'
// Query-key factory and fetchers for GET /api/v1/service-templates and
// GET /api/v1/service-templates/{id} (internal/api/service_templates.go):
// Levelrail's own curated one-click catalog (internal/catalog, ADR 015).
// The list endpoint omits each template's compose body on purpose (cheap
// for a grid); the detail endpoint adds it back in, fetched only once an
// operator picks a specific template.

import {
  useMutation,
  useQuery,
  useQueryClient,
  queryOptions,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { appKeys } from './apps'
import type { ComposeDeployResponse } from './compose'
import type {
  TemplateAccess,
  TemplateMail,
  TemplateManifest,
  TemplateManagedDatabase,
} from '../types/compose'

export const serviceTemplateKeys = {
  all: ['service-templates'] as const,
  list: () => [...serviceTemplateKeys.all, 'list'] as const,
  detail: (id: string) => [...serviceTemplateKeys.all, 'detail', id] as const,
}

// Mirrors serviceTemplateListItem's wire shape exactly.
export interface ServiceTemplateListItem extends TemplateFacts {
  id: string
  name: string
  slogan: string
  category: string
  // Lowercase search and filter slugs from the template manifest.
  tags?: string[]
  documentation_url: string
  // Static pre-deploy advisory, not checked against any node's real
  // available memory (internal/catalog.Template's own doc comment on
  // why). Absent (omitempty) when a template has no advisory.
  recommended_memory_bytes?: number
  requires_gpu?: boolean
  // True when the template's Compose body has a required secret with
  // no default (internal/api/service_templates.go's
  // Router.templateRequiresConfig): the one-click deploy path
  // (useDeployServiceTemplateNow below) isn't safe for these, the UI
  // falls back to the pre-filled wizard step instead.
  requires_configuration: boolean
  icon?: string
  // A manifest template: POST .../install takes its env prompts and domains.
  installable?: boolean
  // Card hints read from the template's Compose body.
  needs_database?: boolean
  has_volume?: boolean
  // Passed the last committed live smoke run (internal/catalog/verified.json).
  verified?: boolean
  // Date of the latest live pass, present only inside the proof freshness window.
  proven_on?: string
  proof_status?: 'proven' | 'stale' | 'failed' | 'none'
  // Why the last live smoke run failed, when it did.
  fail_reason?: string
}

export type LicenseClass =
  | 'permissive'
  | 'copyleft'
  | 'network-copyleft'
  | 'source-available'
  | 'proprietary'

export type TemplateArch = 'amd64' | 'arm64'

// Mirrors internal/api's templateFacts. Every field is optional: an entry
// without a recorded license or verification simply omits it.
export interface TemplateFacts {
  license?: { spdx: string; class: LicenseClass | ''; url?: string }
  listing?: { by: string; vendor_org?: string }
  trust?: {
    level: 'listed' | 'verified' | 'verified_signed'
    evidence_url?: string
  }
  // Smoke passed for this image tag on these architectures. No dates.
  verification?: { tag: string; arches: string[]; run_url?: string }
  arch?: Record<string, 'tested' | 'published' | 'absent' | 'unknown'>
  status?: 'active' | 'deprecated' | 'yanked'
  status_reason?: string
  replaced_by?: string
  // No real-engine pass recorded yet; still installable.
  preview?: boolean
  // Reached only through a domain; does not work on a bare IP.
  needs_domain?: boolean
  // Date the template files last changed, YYYY-MM-DD.
  updated_at?: string
  // Release that first shipped the template, without the leading v.
  added_in?: string
  // True when that release is the running one.
  new_in_version?: boolean
}

// Mirrors serviceTemplateDetail's wire shape: the list item's fields plus
// the full compose.yaml body.
export interface ServiceTemplateDetail extends ServiceTemplateListItem {
  // Optional operator setup notes, plain text with newlines.
  description?: string
  compose: string
  manifest?: TemplateManifest
  requirements: TemplateRequirements
  // After-install checklist (internal/catalog/next_steps.json); absent when none is recorded.
  next_steps?: TemplateNextStep[]
  // How to get in after an install; absent when the template does not record it.
  access?: TemplateAccess
  mail?: TemplateMail
  // Set when the bundled database can be replaced by a managed one.
  managed_database?: TemplateManagedDatabase
}

export interface TemplateNextStep {
  key: 'open_admin' | 'create_login' | 'change_default_login' | 'point_domain'
  path?: string
}

export type RequirementsLevel = 'standard' | 'review' | 'elevated'

export interface TemplateFinding {
  code: string
  severity: 'info' | 'review' | 'elevated'
  services?: string[]
  detail?: string
  message: string
}

export interface TemplateProtection {
  code: string
  label: string
}

export interface TemplateCapability {
  class: string
  tier: 'review' | 'elevated' | 'privileged'
  service: string
  reason: string
  caps?: string[]
}

// Mirrors internal/catalog's Requirements.
export interface TemplateRequirements {
  level: RequirementsLevel
  findings: TemplateFinding[]
  protections: TemplateProtection[]
  capabilities?: TemplateCapability[]
}

export async function fetchServiceTemplates(
  signal?: AbortSignal,
): Promise<ServiceTemplateListItem[]> {
  return (
    (await apiRequest<ServiceTemplateListItem[] | null>(
      '/api/v1/service-templates',
      { fallbackMessage: 'fetch service templates failed', signal },
    )) ?? []
  )
}

export async function fetchServiceTemplate(
  id: string,
  signal?: AbortSignal,
): Promise<ServiceTemplateDetail> {
  const res = await fetch(
    `/api/v1/service-templates/${encodeURIComponent(id)}`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404) {
    throw new ApiError(404, `service template not found: ${id}`)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch service template failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as ServiceTemplateDetail
}

// Same shared-options pattern appListQueryOptions/appDetailQueryOptions
// establish (queries/apps.ts): one definition a route loader and a
// component's useQuery call can both share. staleTime matches
// databaseEnginesQueryOptions' own reasoning: this catalog only changes
// when the control plane itself is upgraded, not during a normal session.
export function serviceTemplatesQueryOptions() {
  return queryOptions({
    queryKey: serviceTemplateKeys.list(),
    queryFn: ({ signal }) => fetchServiceTemplates(signal),
    staleTime: 60_000,
  })
}

export function serviceTemplateQueryOptions(id: string) {
  return queryOptions({
    queryKey: serviceTemplateKeys.detail(id),
    queryFn: ({ signal }) => fetchServiceTemplate(id, signal),
    staleTime: 60_000,
  })
}

export function useServiceTemplates() {
  return useQuery(serviceTemplatesQueryOptions())
}

// enabled: !!id so this stays idle until a template is actually picked,
// same reasoning useApp-style detail hooks already follow elsewhere.
export function useServiceTemplate(id: string) {
  return useQuery({
    ...serviceTemplateQueryOptions(id),
    enabled: !!id,
  })
}

// POST /api/v1/service-templates/{id}/deploy
// (internal/api/service_templates.go's handleDeployServiceTemplateNow):
// the one-click fast path for a template with no required, default-less
// secret. The backend picks the app name (a slugified, collision-
// checked id) and deploys with whatever defaults the template's own
// Compose body already declares, reusing the exact same
// deployComposeBody core useDeployCompose's endpoint calls, so the
// response is the same ComposeDeployResponse shape.
export async function deployServiceTemplateNow(
  id: string,
): Promise<ComposeDeployResponse> {
  const res = await fetch(
    `/api/v1/service-templates/${encodeURIComponent(id)}/deploy`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `deploy service template failed: ${res.status}`,
      ),
    )
  }
  const body = (await res.json()) as ComposeDeployResponse
  throwIfHeld(res.status, body)
  return body
}

// Same cache-write shape useDeployCompose already establishes: every
// returned service is a full AppDetail, written straight into its own
// detail cache entry.
export function useDeployServiceTemplateNow() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: deployServiceTemplateNow,
    onSuccess: (result) => {
      for (const service of result.services) {
        queryClient.setQueryData(appKeys.detail(service.name), service)
      }
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
    },
  })
}
