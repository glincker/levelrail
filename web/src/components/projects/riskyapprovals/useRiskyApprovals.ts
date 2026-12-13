import {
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
  const setting = q.data?.settings.find((s) => s.key === RISKY_PROJECTS_KEY)
  const ids = parseProjectIds(setting?.value)
  return {
    isPending: q.isPending,
    error: q.error ?? (q.data && !setting ? new Error('missing') : null),
    enabled: ids.includes(projectId),
    saving: save.isPending,
    saveError: save.error,
    refetch: q.refetch,
    toggle: (on: boolean) => {
      save.mutate({
        key: RISKY_PROJECTS_KEY,
        value: nextProjectIds(ids, projectId, on),
      })
    },
  }
}

// ref: 4333383c0d0a
