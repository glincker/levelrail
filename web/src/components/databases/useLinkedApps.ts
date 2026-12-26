import { useDatabaseLinks } from '../../queries/databaseLinks'

// Callers mount this only inside an open dialog, so links are read when they matter.
export function useLinkedApps(name: string) {
  const links = useDatabaseLinks(name)
  return {
    apps: [...new Set((links.data ?? []).map((l) => l.app))],
    isPending: links.isPending,
    isError: links.isError,
  }
}

// ref: d415cfffa4e6
