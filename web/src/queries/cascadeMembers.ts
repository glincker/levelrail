import { useQuery } from '@tanstack/react-query'
import { appKeys, fetchApps } from './apps'
import { databaseKeys, fetchDatabases } from './databases'

export interface CascadeMember {
  kind: 'app' | 'database'
  name: string
}

export interface CascadeScope {
  kind: 'project' | 'environment'
  id: string
}

// Unscoped lists, so the header scope filter cannot hide what will be deleted.
export function useCascadeMembers(scope: CascadeScope, enabled: boolean) {
  const apps = useQuery({
    queryKey: appKeys.list(),
    queryFn: ({ signal }) => fetchApps(undefined, undefined, signal),
    enabled,
  })
  const databases = useQuery({
    queryKey: databaseKeys.list(),
    queryFn: ({ signal }) => fetchDatabases(undefined, undefined, signal),
    enabled,
  })
  const field = scope.kind === 'project' ? 'project_id' : 'environment_id'
  const members: CascadeMember[] = [
    ...(apps.data ?? [])
      .filter((a) => a[field] === scope.id)
      .map((a) => ({ kind: 'app' as const, name: a.name })),
    // Databases have no environment, so only a project delete can include them.
    ...(databases.data ?? [])
      .filter((d) => scope.kind === 'project' && d.project_id === scope.id)
      .map((d) => ({ kind: 'database' as const, name: d.name })),
  ]
  return {
    members,
    ready: apps.isSuccess && databases.isSuccess,
    error: apps.error ?? databases.error,
  }
}

// ref: d0e3eeeea1e1
