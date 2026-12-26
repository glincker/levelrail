import { useCallback } from 'react'
import { useNavigate } from '@tanstack/react-router'

export const APP_PALETTE_ACTIONS = [
  'deploy',
  'restart',
  'stop',
  'start',
  'rollback',
] as const
export type AppPaletteAction = (typeof APP_PALETTE_ACTIONS)[number]

export const DATABASE_PALETTE_ACTIONS = [
  'backup',
  'restart',
  'start',
  'stop',
] as const
export type DatabasePaletteAction = (typeof DATABASE_PALETTE_ACTIONS)[number]

function pick<T extends string>(
  allowed: readonly T[],
  value: unknown,
): T | undefined {
  return allowed.find((a) => a === value)
}

export function parseAppAction(value: unknown): AppPaletteAction | undefined {
  return pick(APP_PALETTE_ACTIONS, value)
}

export function parseDatabaseAction(
  value: unknown,
): DatabasePaletteAction | undefined {
  return pick(DATABASE_PALETTE_ACTIONS, value)
}

export const DATABASE_DIALOGS = ['connect-app'] as const
export type DatabaseDialog = (typeof DATABASE_DIALOGS)[number]

export function parseDatabaseDialog(
  value: unknown,
): DatabaseDialog | undefined {
  return pick(DATABASE_DIALOGS, value)
}

/** Drops a one-shot param from the URL so a reload never replays it. */
export function useClearActionParam(param: 'action' | 'domain' = 'action') {
  const navigate = useNavigate()
  return useCallback(() => {
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) =>
        param === 'domain'
          ? { ...prev, domain: undefined }
          : { ...prev, action: undefined },
      replace: true,
    })
  }, [navigate, param])
}
