import { useNameFree } from './useNameFree'

/** true when the database name is free, false when taken, undefined while unknown. */
export function useDatabaseNameFree(name: string, enabled: boolean) {
  return useNameFree('database', name, enabled)
}
