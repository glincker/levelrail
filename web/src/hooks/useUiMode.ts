import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import {
  putServerUiMode,
  serverUiModeQueryOptions,
} from '../queries/uiModeSync'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_EFFECTIVE_STORAGE_KEY,
  UI_MODE_KEY,
  UI_MODE_SETTING_KEYS,
  UI_MODE_USER_STORAGE_KEY,
  effectiveMode,
} from '../lib/uiMode'
import { readRaw, useStoredRaw, writeRaw } from '../lib/usage/localStore'
import {
  LEGACY_MODES,
  isStoredMode,
  normalizeMode,
  type UsageMode,
} from '../lib/usage/modes'
import { RANKING, type ModeRanking } from '../lib/usage/ranking'

/** Effective mode: the per-user override (server first, local copy as instant cache), then the instance setting. */
export function useUiMode(): {
  mode: UsageMode | null
  /** The stored choice predates the four modes. */
  legacy: boolean
  instance: string
  dismissed: boolean
  loaded: boolean
} {
  const user = useStoredRaw(UI_MODE_USER_STORAGE_KEY)
  const dismissed = useStoredRaw(UI_MODE_DISMISSED_STORAGE_KEY)
  const { data } = useRuntimeSettings(UI_MODE_SETTING_KEYS)
  const server = useQuery(serverUiModeQueryOptions()).data
  useEffect(() => {
    if (!server?.available) return
    if (server.mode) {
      if (readRaw(UI_MODE_USER_STORAGE_KEY) !== server.mode)
        writeRaw(UI_MODE_USER_STORAGE_KEY, server.mode)
    } else {
      // A choice made before server storage existed moves up once.
      const local = readRaw(UI_MODE_USER_STORAGE_KEY)
      if (isStoredMode(local))
        void putServerUiMode(local).catch(() => undefined)
    }
  }, [server])
  const row = data?.settings.find((s) => s.key === UI_MODE_KEY)
  const instance = typeof row?.value === 'string' ? row.value : ''
  const mode = effectiveMode(instance, user)
  const loaded = data !== undefined
  useEffect(() => {
    if (loaded && readRaw(UI_MODE_EFFECTIVE_STORAGE_KEY) !== mode)
      writeRaw(UI_MODE_EFFECTIVE_STORAGE_KEY, mode)
  }, [loaded, mode])
  return {
    mode,
    legacy: (LEGACY_MODES as readonly string[]).includes(user ?? instance),
    instance,
    dismissed: dismissed === '1',
    loaded,
  }
}

export function useModeRanking(): ModeRanking {
  return RANKING[normalizeMode(useStoredRaw(UI_MODE_EFFECTIVE_STORAGE_KEY))]
}
