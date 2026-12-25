import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { SchemaDiff } from './databaseBranches'
import { databaseKeys, fetchDatabases } from './databases'

// Wire shape of GET /api/v1/databases/{name}/schema-compare (internal/api/database_schema_compare.go).
export type SchemaCompare = Omit<SchemaDiff, 'branch' | 'against'> & {
  database: string
  with: string
}

async function fetchSchemaCompare(
  name: string,
  other: string,
): Promise<SchemaCompare> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/schema-compare?with=${encodeURIComponent(other)}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `compare schemas failed: ${res.status}`),
    )
  }
  return (await res.json()) as SchemaCompare
}

// A comparison is a point in time read, so it never refetches by itself.
export function useSchemaCompare(name: string, other: string) {
  return useQuery({
    queryKey: ['schema-compare', name, other] as const,
    queryFn: () => fetchSchemaCompare(name, other),
    enabled: name !== '' && other !== '' && name !== other,
    retry: false,
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
}

// Ignores the environment and project scope: staging and production are usually in different ones.
export function useComparableDatabases(enabled = true) {
  return useQuery({
    queryKey: databaseKeys.list(),
    queryFn: () => fetchDatabases(),
    enabled,
    select: (list) =>
      list
        .filter((d) => d.engine === 'postgres' && !d.provision_state)
        .map((d) => d.name),
  })
}
