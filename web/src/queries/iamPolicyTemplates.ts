import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { iamPolicyKeys } from './iamPolicies'
import type {
  PolicyDocument,
  PolicyResource,
  PrincipalType,
} from './iamPolicies'

export interface PolicyTemplateParam {
  name: string
  description: string
  required: boolean
  kind?: 'environment' | 'app' | 'database' | 'project'
}

export interface PolicyTemplate {
  id: string
  name: string
  description: string
  params: PolicyTemplateParam[]
  document: PolicyDocument
}

export interface PolicyTemplateList {
  version: number
  templates: PolicyTemplate[]
}

export interface ApplyTemplateRequest {
  id: string
  params: Record<string, string>
  attach?: { principal_type: PrincipalType; principal_id: string }
}

export interface ApplyTemplateResponse {
  policy: PolicyResource
  attached: boolean
}

export const policyTemplateKeys = {
  all: ['iam-policy-templates'] as const,
}

export async function fetchPolicyTemplates(
  signal?: AbortSignal,
): Promise<PolicyTemplateList> {
  return apiRequest<PolicyTemplateList>('/api/v1/iam/policy-templates', {
    fallbackMessage: 'fetch policy templates failed',
    signal,
  })
}

export function policyTemplatesQueryOptions() {
  return queryOptions({
    queryKey: policyTemplateKeys.all,
    queryFn: ({ signal }) => fetchPolicyTemplates(signal),
  })
}

export async function applyPolicyTemplate(
  req: ApplyTemplateRequest,
): Promise<ApplyTemplateResponse> {
  return apiRequest<ApplyTemplateResponse>(
    `/api/v1/iam/policy-templates/${encodeURIComponent(req.id)}/apply`,
    {
      method: 'POST',
      body: { params: req.params, attach: req.attach },
      fallbackMessage: 'apply policy template failed',
    },
  )
}

export function useApplyPolicyTemplate() {
  const queryClient = useQueryClient()
  return useMutation<ApplyTemplateResponse, ApiError, ApplyTemplateRequest>({
    mutationFn: applyPolicyTemplate,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: iamPolicyKeys.all })
    },
  })
}

// Fills {param} placeholders the server leaves in a parameterized template.
export function renderTemplateDocument(
  template: PolicyTemplate,
  params: Record<string, string>,
): PolicyDocument {
  const fill = (value: string) =>
    value.replace(/\{(\w+)\}/g, (match, key: string) => {
      const filled = params[key]
      return filled ? filled : match
    })
  return {
    Statement: template.document.Statement.map((s) => ({
      Effect: s.Effect,
      Action: s.Action,
      Resource: s.Resource.map(fill),
    })),
  }
}
