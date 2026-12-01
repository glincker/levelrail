import { useSyncExternalStore } from 'react'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_KEY,
  UI_MODE_USER_STORAGE_KEY,
  effectiveMode,
  readLocal,
  writeLocal,
  type UiMode,
} from '../lib/uiMode'

const listeners = new Set<() => void>()

function subscribe(cb: () => void) {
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

/** Effective mode: the per-browser override first, then the instance setting. */
export function useUiMode(): {
  mode: UiMode | null
  instance: string
  dismissed: boolean
  loaded: boolean
} {
  const user = useSyncExternalStore(subscribe, userRaw, userRaw)
  const dismissed = useSyncExternalStore(subscribe, dismissedRaw, dismissedRaw)
  const { data } = useRuntimeSettings()
  const row = data?.settings.find((s) => s.key === UI_MODE_KEY)
  const instance = typeof row?.value === 'string' ? row.value : ''
  return {
    mode: effectiveMode(instance, user),
    instance,
    dismissed: dismissed === '1',
    loaded: data !== undefined,
  }
}
