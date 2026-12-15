import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'

// Matches dbaccess.Extension in internal/dbaccess/extensions.go.
export interface DatabaseExtension {
  name: string
  default_version: string
  installed_version?: string
  installed: boolean
  comment?: string
}

export const databaseExtensionKeys = {
  list: (name: string) => [...databaseKeys.detail(name), 'extensions'] as const,
}

const base = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/extensions`

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export function useDatabaseExtensions(name: string, enabled: boolean) {
  return useQuery({
    queryKey: databaseExtensionKeys.list(name),
    enabled,
    retry: false,
    queryFn: async ({ signal }): Promise<DatabaseExtension[]> => {
      const res = await fetch(base(name), { signal })
      if (!res.ok) return fail(res, 'fetch extensions')
      const body = (await res.json()) as { extensions?: DatabaseExtension[] }
      return body.extensions ?? []
    },
  })
}

export function useEnableDatabaseExtension(name: string) {
  return useApiMutation<DatabaseExtension, string>({
    meta: { errorToast: false },
    invalidate: [databaseExtensionKeys.list(name)],
    fn: async (ext) => {
      const res = await fetch(`${base(name)}/${encodeURIComponent(ext)}`, {
        method: 'PUT',
      })
      if (!res.ok) return fail(res, 'enable extension')
      return (await res.json()) as DatabaseExtension
    },
  })
}

export interface DisableExtensionVars {
  ext: string
  cascade: boolean
}

export function useDisableDatabaseExtension(name: string) {
  return useApiMutation<DatabaseExtension, DisableExtensionVars>({
    meta: { errorToast: false },
    invalidate: [databaseExtensionKeys.list(name)],
    fn: async ({ ext, cascade }) => {
      const qs = cascade ? '?cascade=true' : ''
      const res = await fetch(`${base(name)}/${encodeURIComponent(ext)}${qs}`, {
        method: 'DELETE',
      })
      if (!res.ok) return fail(res, 'disable extension')
      return (await res.json()) as DatabaseExtension
    },
  })
}

// ref: 731385eb047b
