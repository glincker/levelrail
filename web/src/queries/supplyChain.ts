// Fetchers and hooks for the supply chain routes (internal/api/supplychain.go).
// Non-suspense on purpose: a control plane without the feature (501) or a
// deploy without an SBOM (404) must never block the page the section sits on.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  SbomSummary,
  SupplyChainSettings,
  SupplyChainSettingsInput,
  VulnReport,
} from '../types/supplyChain'
import { appKeys } from './apps'
import { deployAttemptKeys } from './deployAttempts'
import { deploymentKeys } from './deployments'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '@/lib/apiRequest'

export const supplyChainKeys = {
  settings: (appName: string) =>
    [...appKeys.detail(appName), 'supply-chain'] as const,
  sbom: (appName: string, deploymentId: string) =>
    [...appKeys.detail(appName), 'supply-chain', 'sbom', deploymentId] as const,
  vulns: (appName: string, deploymentId: string) =>
    [
      ...appKeys.detail(appName),
      'supply-chain',
      'vulns',
      deploymentId,
    ] as const,
}

const SETTINGS_STALE_MS = 30_000

function appUrl(appName: string, suffix = ''): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/supply-chain${suffix}`
}

function deploymentUrl(
  appName: string,
  deploymentId: string,
  leaf: string,
): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/deployments/${encodeURIComponent(deploymentId)}/${leaf}`
}

export function supplyChainSettingsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: supplyChainKeys.settings(appName),
    queryFn: ({ signal }) =>
      apiRequest<SupplyChainSettings>(appUrl(appName), {
        signal,
        fallbackMessage: 'fetch supply chain settings failed',
      }),
    retry: false,
    staleTime: SETTINGS_STALE_MS,
  })
}

export function useSupplyChainSettings(appName: string) {
  return useQuery(supplyChainSettingsQueryOptions(appName))
}

export function useSbom(
  appName: string,
  deploymentId: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: supplyChainKeys.sbom(appName, deploymentId),
    queryFn: ({ signal }) =>
      apiRequest<SbomSummary>(deploymentUrl(appName, deploymentId, 'sbom'), {
        signal,
        fallbackMessage: 'fetch sbom failed',
      }),
    enabled,
    retry: false,
  })
}

export function useVulnerabilities(
  appName: string,
  deploymentId: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: supplyChainKeys.vulns(appName, deploymentId),
    queryFn: ({ signal }) =>
      apiRequest<VulnReport>(
        deploymentUrl(appName, deploymentId, 'vulnerabilities'),
        { signal, fallbackMessage: 'fetch vulnerabilities failed' },
      ),
    enabled,
    retry: false,
  })
}

export function useSetSupplyChain(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<SupplyChainSettings, ApiError, SupplyChainSettingsInput>({
    mutationFn: (input) =>
      apiRequest<SupplyChainSettings>(appUrl(appName), {
        method: 'PUT',
        body: input,
        fallbackMessage: 'save supply chain settings failed',
      }),
    onSuccess: (settings) => {
      queryClient.setQueryData(supplyChainKeys.settings(appName), settings)
    },
  })
}

export function useOverrideScanGate(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<SupplyChainSettings, ApiError, string>({
    mutationFn: (reason) =>
      apiRequest<SupplyChainSettings>(appUrl(appName, '/override'), {
        method: 'POST',
        body: { reason },
        fallbackMessage: 'arm scan gate override failed',
      }),
    onSuccess: (settings) => {
      queryClient.setQueryData(supplyChainKeys.settings(appName), settings)
    },
  })
}

export function useScanDeployment(appName: string, deploymentId: string) {
  const queryClient = useQueryClient()
  return useMutation<VulnReport, ApiError, void>({
    mutationFn: () =>
      apiRequest<VulnReport>(deploymentUrl(appName, deploymentId, 'scan'), {
        method: 'POST',
        fallbackMessage: 'scan deployment failed',
      }),
    onSuccess: (report) => {
      queryClient.setQueryData(
        supplyChainKeys.vulns(appName, deploymentId),
        report,
      )
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(appName),
      })
      void queryClient.invalidateQueries({ queryKey: deploymentKeys.all })
    },
  })
}
