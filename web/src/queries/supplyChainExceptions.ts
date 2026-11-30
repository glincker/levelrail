// Per-app CVE exceptions on the scan gate (internal/api/supplychain_exceptions.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import type {
  ScanException,
  ScanExceptionInput,
  ScanExceptionList,
} from '../types/supplyChain'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const scanExceptionKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'supply-chain', 'exceptions'] as const,
}

function url(appName: string, id?: string): string {
  const base = `/api/v1/apps/${encodeURIComponent(appName)}/supply-chain/exceptions`
  return id === undefined ? base : `${base}/${encodeURIComponent(id)}`
}

async function ok(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

export function scanExceptionsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: scanExceptionKeys.list(appName),
    queryFn: async () =>
      (await (
        await ok(await fetch(url(appName)), 'fetch scan exceptions')
      ).json()) as ScanExceptionList,
    retry: false,
  })
}

export function useScanExceptions(appName: string, enabled: boolean) {
  return useQuery({ ...scanExceptionsQueryOptions(appName), enabled })
}

export function useAddScanException(appName: string) {
  return useApiMutation<ScanException, ScanExceptionInput>({
    meta: { errorToast: false },
    fn: async (input) =>
      (await (
        await ok(
          await fetch(url(appName), {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(input),
          }),
          'add scan exception',
        )
      ).json()) as ScanException,
    invalidate: [scanExceptionKeys.list(appName)],
  })
}

export function useRemoveScanException(appName: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    fn: async (id) => {
      await ok(
        await fetch(url(appName, id), { method: 'DELETE' }),
        'remove scan exception',
      )
    },
    invalidate: [scanExceptionKeys.list(appName)],
  })
}
