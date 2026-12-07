import { useState } from 'react'
import { useRuntimeSettings } from '../queries/runtimeSettings'
import { ApiError } from './apiError'
import type { AppListEntry, AppTarget } from '../types/appDetail'

const SETTING_KEY = 'k8s.app_target_enabled'

// Cluster apps carry a target; the local runtime does not run them.
export function hasClusterTarget(app: {
  target?: AppTarget
}): app is { target: AppTarget } {
  return app.target?.kind === 'kubernetes'
}

export function splitClusterApps(apps: readonly AppListEntry[]): {
  local: AppListEntry[]
  cluster: AppListEntry[]
} {
  const local: AppListEntry[] = []
  const cluster: AppListEntry[] = []
  for (const app of apps) (hasClusterTarget(app) ? cluster : local).push(app)
  return { local, cluster }
}

// Off until the owner turns the runtime setting on; unreadable counts as off.
export function useAppTargetEnabled(enabled: boolean): boolean {
  const settings = useRuntimeSettings([SETTING_KEY]).data?.settings
  if (!enabled) return false
  return settings?.find((s) => s.key === SETTING_KEY)?.value === true
}

const TARGET_ERRORS = [
  'disabled',
  'root_only',
  'cluster_unknown',
  'cluster_not_connected',
  'unsupported',
  'immutable',
] as const

export type TargetErrorSuffix = (typeof TARGET_ERRORS)[number]

// Maps a k8s_app_target_* code to its i18n key suffix, or null for any other error.
export function targetErrorKey(error: unknown): TargetErrorSuffix | null {
  if (!(error instanceof ApiError) || !error.code) return null
  const suffix = error.code.replace('k8s_app_target_', '')
  return error.code.startsWith('k8s_app_target_')
    ? (TARGET_ERRORS.find((e) => e === suffix) ?? null)
    : null
}

export interface K8sTargetValue {
  enabled: boolean
  cluster: string
  namespace: string
}

export const EMPTY_K8S_TARGET: K8sTargetValue = {
  enabled: false,
  cluster: '',
  namespace: 'default',
}

// Holds the target choice for a dialog form and clears it when the dialog
// closes. Resets during render (adjust-state-on-prop-change), not in an effect.
export function useK8sTargetState(open: boolean) {
  const [value, setValue] = useState<K8sTargetValue>(EMPTY_K8S_TARGET)
  const [wasOpen, setWasOpen] = useState(open)
  if (wasOpen !== open) {
    setWasOpen(open)
    if (!open) setValue(EMPTY_K8S_TARGET)
  }
  return [value, setValue] as const
}
