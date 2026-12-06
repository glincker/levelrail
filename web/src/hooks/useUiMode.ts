import { useEffect, useSyncExternalStore } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import {
  putServerUiMode,
  serverUiModeQueryOptions,
} from '../queries/uiModeSync'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_KEY,
  UI_MODE_SETTING_KEYS,
  UI_MODE_USER_STORAGE_KEY,
  effectiveMode,
  isUiMode,
  readLocal,
  writeLocal,
  type UiMode,
} from '../lib/uiMode'

const listeners = new Set<() => void>()

export function subscribeLocalMode(cb: () => void) {
  listeners.add(cb)
  return () => {
    listeners.delete(cb)
  }
}

export function setLocalMode(key: string, value: string | null) {
  writeLocal(key, value)
  listeners.forEach((l) => l())
}

const userRaw = () => readLocal(UI_MODE_USER_STORAGE_KEY)
const dismissedRaw = () => readLocal(UI_MODE_DISMISSED_STORAGE_KEY)

/** Effective mode: the per-user override (server first, local copy as instant cache), then the instance setting. */
export function useUiMode(): {
  mode: UiMode | null
  instance: string
  dismissed: boolean
  loaded: boolean
} {
  const user = useSyncExternalStore(subscribeLocalMode, userRaw, userRaw)
  const dismissed = useSyncExternalStore(
    subscribeLocalMode,
    dismissedRaw,
    dismissedRaw,
  )
  const { data } = useRuntimeSettings(UI_MODE_SETTING_KEYS)
  const server = useQuery(serverUiModeQueryOptions()).data
  useEffect(() => {
    if (!server?.available) return
    if (server.mode) {
      if (userRaw() !== server.mode)
        setLocalMode(UI_MODE_USER_STORAGE_KEY, server.mode)
    } else if (isUiMode(userRaw())) {
      // A choice made before server storage existed moves up once.
      void putServerUiMode(userRaw() as UiMode).catch(() => undefined)
    }
  }, [server])
  const row = data?.settings.find((s) => s.key === UI_MODE_KEY)
  const instance = typeof row?.value === 'string' ? row.value : ''
  return {
    mode: effectiveMode(instance, user),
    instance,
    dismissed: dismissed === '1',
    loaded: data !== undefined,
  }
}
