import { isReservedName } from '@/components/databaseFlow/logic'

export const DEFAULT_QUICK_ENGINE = 'postgres'

export interface QuickDatabaseDraft {
  enabled: boolean
  engine: string
  /** null follows the app name until the user types one. */
  name: string | null
}

export const NO_QUICK_DATABASE: QuickDatabaseDraft = {
  enabled: false,
  engine: DEFAULT_QUICK_ENGINE,
  name: null,
}

export function quickDatabaseName(appName: string): string {
  const base = appName.trim()
  return base ? `${base}-db` : ''
}

export type QuickDatabaseProblem = 'required' | 'reserved' | 'taken'

export function quickDatabaseProblem(
  engine: string,
  name: string,
  free: boolean | undefined,
): QuickDatabaseProblem | null {
  if (name.trim() === '') return 'required'
  if (isReservedName(engine, name.trim())) return 'reserved'
  return free === false ? 'taken' : null
}

// ref: 6fae5ea1b6c7
