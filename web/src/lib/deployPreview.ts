import type { ProjectPlanStep } from '../queries/projectServices'

export type DeployChangeKind = 'image' | 'env' | 'ports'

export interface DeployPreviewChip {
  ref: string
  name: string
  kind: string
  // Sub chips: which parts would change, with the env key count.
  changes: { kind: DeployChangeKind; count: number }[]
}

export function deployPreviewChips(
  steps: readonly ProjectPlanStep[] | null | undefined,
): DeployPreviewChip[] {
  return (steps ?? [])
    .filter((s) => s.action === 'deploy')
    .map((s) => {
      const c = s.changes
      const envCount =
        (c?.env_added?.length ?? 0) +
        (c?.env_removed?.length ?? 0) +
        (c?.env_changed?.length ?? 0)
      const changes: DeployPreviewChip['changes'] = []
      if (c?.image) changes.push({ kind: 'image', count: 1 })
      if (envCount > 0) changes.push({ kind: 'env', count: envCount })
      if (c?.ports) changes.push({ kind: 'ports', count: 1 })
      return { ref: s.ref, name: s.name, kind: s.kind, changes }
    })
}

// ref: e62eac296696
