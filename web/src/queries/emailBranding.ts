// GET/PUT /api/v1/settings/email/branding and its preview endpoint
// (internal/api/email_branding.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '@/lib/apiRequest'

export const emailBrandingKey = ['email-settings', 'branding'] as const

export interface EmailFooterLink {
  label: string
  url: string
}

export interface EmailBranding {
  logo_url: string
  brand_color: string
  footer_text: string
  footer_address: string
  footer_links: EmailFooterLink[]
  show_powered_by: boolean
  default_brand_color?: string
  max_footer_links?: number
  variables?: string[]
}

export interface EmailBrandingPreview {
  subject: string
  html: string
  text: string
}

function send<T>(
  method: 'GET' | 'PUT' | 'POST',
  path: string,
  body?: EmailBranding,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    signal,
    fallbackMessage: 'email branding request failed',
  })
}

export function emailBrandingQueryOptions() {
  return queryOptions({
    queryKey: emailBrandingKey,
    queryFn: ({ signal }) =>
      send<EmailBranding>(
        'GET',
        '/api/v1/settings/email/branding',
        undefined,
        signal,
      ),
    staleTime: 60_000,
  })
}

export function useEmailBranding() {
  return useQuery(emailBrandingQueryOptions())
}

export function useUpdateEmailBranding() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (b: EmailBranding) =>
      send<EmailBranding>('PUT', '/api/v1/settings/email/branding', b),
    onSuccess: (saved) => {
      queryClient.setQueryData(emailBrandingKey, saved)
    },
  })
}

export function usePreviewEmailBranding() {
  return useMutation({
    mutationFn: (b: EmailBranding) =>
      send<EmailBrandingPreview>(
        'POST',
        '/api/v1/settings/email/branding/preview',
        b,
      ),
  })
}
