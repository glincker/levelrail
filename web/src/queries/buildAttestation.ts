// Latest build attestation of an app, checked by the server (internal/api/build_attestation.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'
import { appKeys } from './apps'
import type { BuildAttestationResult } from '../types/buildAttestation'

export const buildAttestationKeys = {
  latest: (appName: string) =>
    [...appKeys.detail(appName), 'build-attestation', 'latest'] as const,
}

const ATTESTATION_STALE_MS = 30_000

// A 404 means the build has nothing to attest, which the panel shows as missing, not as an error.
export function useLatestBuildAttestation(appName: string) {
  return useQuery({
    queryKey: buildAttestationKeys.latest(appName),
    queryFn: async ({ signal }): Promise<BuildAttestationResult | null> => {
      try {
        return await apiRequest<BuildAttestationResult>(
          `/api/v1/apps/${encodeURIComponent(appName)}/builds/latest/attestation?verify=1`,
          { signal, fallbackMessage: 'load build attestation failed' },
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null
        throw err
      }
    },
    retry: false,
    staleTime: ATTESTATION_STALE_MS,
  })
}

// ref: c190e8a80a50
