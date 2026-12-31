// Preflight checks run on demand, so both are mutations rather than cached
// queries: nothing fires until an operator asks.
import { useMutation, useQuery } from '@tanstack/react-query'
import type { PreflightReport, PreflightRequest } from '../types/preflight'
import { apiRequest } from '../lib/apiRequest'

async function postPreflight(
  url: string,
  body: PreflightRequest,
  signal?: AbortSignal,
): Promise<PreflightReport> {
  return apiRequest<PreflightReport>(url, {
    method: 'POST',
    body,
    fallbackMessage: 'preflight failed',
    signal,
  })
}

export function usePreflightApp(appName: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (body: PreflightRequest = {}) =>
      postPreflight(
        `/api/v1/apps/${encodeURIComponent(appName)}/preflight`,
        body,
      ),
  })
}

// Ports the image declares; an empty image asks nothing.
export function useImageExposedPorts(image: string) {
  return useQuery({
    queryKey: ['preflight', 'image-ports', image],
    enabled: image !== '',
    retry: false,
    staleTime: 60_000,
    queryFn: async ({ signal }) => {
      const report = await postPreflight('/api/v1/preflight', { image }, signal)
      return report.checks.find((c) => c.image_ports)?.image_ports ?? []
    },
  })
}

export function usePreflightNewApp() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (body: PreflightRequest) =>
      postPreflight('/api/v1/preflight', body),
  })
}
