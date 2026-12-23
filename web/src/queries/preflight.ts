// Preflight checks run on demand, so both are mutations rather than cached
// queries: nothing fires until an operator asks.
import { useMutation, useQuery } from '@tanstack/react-query'
import type { PreflightReport, PreflightRequest } from '../types/preflight'
import { ApiError, readErrorMessage } from '../lib/apiError'

async function postPreflight(
  url: string,
  body: PreflightRequest,
): Promise<PreflightReport> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `preflight failed: ${res.status}`),
    )
  }
  return (await res.json()) as PreflightReport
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
    queryFn: async () => {
      const report = await postPreflight('/api/v1/preflight', { image })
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
