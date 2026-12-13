import { useState } from 'react'
import {
  SettingConflictError,
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../../queries/runtimeSettings'

export const RISKY_PROJECTS_KEY = 'approvals.risky_projects'

// The saved list can arrive as an array or a comma string; always return clean ids.
export function parseProjectIds(value: unknown): string[] {
  const raw = Array.isArray(value)
    ? value
    : typeof value === 'string'
      ? value.split(',')
      : []
  return raw.map((v) => String(v).trim()).filter((v) => v !== '')
}

// Adds or removes only this project, keeping every other id in the shared list.
export function nextProjectIds(
  current: string[],
  projectId: string,
  on: boolean,
): string[] {
  const rest = current.filter((id) => id !== projectId)
  return on ? [...rest, projectId] : rest
}

export function useRiskyApprovals(projectId: string) {
  const q = useRuntimeSettings([RISKY_PROJECTS_KEY])
  const save = useSetRuntimeSetting()
  const [conflicted, setConflicted] = useState(false)
  const setting = q.data?.settings.find((s) => s.key === RISKY_PROJECTS_KEY)
  const ids = parseProjectIds(setting?.value)

  // Guard with the read-time stamp, or the read value when the setting was never saved.
  const write = (base: string[], stamp: string | undefined, on: boolean) =>
    save.mutateAsync({
      key: RISKY_PROJECTS_KEY,
      value: nextProjectIds(base, projectId, on),
      ...(stamp ? { expectUpdatedAt: stamp } : { expectValue: base }),
    })

  const toggle = async (on: boolean) => {
    setConflicted(false)
    try {
      await write(ids, setting?.updated_at, on)
    } catch (err) {
      if (!(err instanceof SettingConflictError)) return
      // One retry on the server's current list so other projects' changes survive.
      try {
        await write(
          parseProjectIds(err.current.value),
          err.current.updated_at,
          on,
        )
      } catch (err2) {
        if (!(err2 instanceof SettingConflictError)) return
        setConflicted(true)
        void q.refetch()
      }
    }
  }

  return {
    isPending: q.isPending,
    error: q.error ?? (q.data && !setting ? new Error('missing') : null),
    enabled: ids.includes(projectId),
    saving: save.isPending,
    saveError: conflicted ? null : save.error,
    conflicted,
    refetch: q.refetch,
    toggle: (on: boolean) => {
      void toggle(on)
    },
  }
}

// ref: 4333383c0d0a
