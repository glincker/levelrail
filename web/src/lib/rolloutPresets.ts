import type { RolloutPolicy } from '../queries/appRollout'

export type RolloutPresetId =
  'zeroDowntime' | 'balanced' | 'fast' | 'oneAtATime'

export interface RolloutPresetDef {
  id: RolloutPresetId
  values: Pick<RolloutPolicy, 'max_surge' | 'max_unavailable' | 'min_available'>
}

// Same field syntax as app.yaml rollout: a count or a percent.
export const ROLLOUT_PRESETS: readonly RolloutPresetDef[] = [
  {
    id: 'zeroDowntime',
    values: { max_surge: '25%', max_unavailable: '0', min_available: '' },
  },
  {
    id: 'balanced',
    values: { max_surge: '25%', max_unavailable: '25%', min_available: '' },
  },
  {
    id: 'fast',
    values: { max_surge: '100%', max_unavailable: '50%', min_available: '' },
  },
  {
    id: 'oneAtATime',
    values: { max_surge: '0', max_unavailable: '1', min_available: '' },
  },
]

/** Turns a count or percent into replicas; empty or invalid gives the fallback. */
export function resolveReplicas(
  raw: string | undefined,
  replicas: number,
  mode: 'up' | 'down',
  fallback = 0,
): number {
  const v = (raw ?? '').trim()
  if (!/^\d+%?$/.test(v)) return fallback
  if (!v.endsWith('%')) return Number(v)
  const exact = (replicas * Number(v.slice(0, -1))) / 100
  return mode === 'up' ? Math.ceil(exact) : Math.floor(exact)
}

export interface RolloutShape {
  surge: number
  unavailable: number
  /** Lowest share of replicas serving, 0 to 100. */
  capacityPct: number
}

export function rolloutShape(
  policy: RolloutPolicy,
  replicas: number,
  defaults?: { max_surge: number; max_unavailable: number },
): RolloutShape {
  const total = Math.max(1, replicas)
  const surge = resolveReplicas(
    policy.max_surge,
    total,
    'up',
    defaults?.max_surge ?? 0,
  )
  const maxUnavailable = resolveReplicas(
    policy.max_unavailable,
    total,
    'down',
    defaults?.max_unavailable ?? 0,
  )
  const floor = resolveReplicas(policy.min_available, total, 'up', 0)
  const unavailable = Math.min(
    total,
    Math.max(0, Math.min(maxUnavailable, total - floor)),
  )
  return {
    surge,
    unavailable,
    capacityPct: Math.round(((total - unavailable) / total) * 100),
  }
}

const norm = (v: string | undefined) => (v ?? '').trim()

/** The preset whose fields all equal the draft, or null. */
export function matchRolloutPreset(
  policy: RolloutPolicy,
): RolloutPresetId | null {
  const hit = ROLLOUT_PRESETS.find((p) =>
    (Object.keys(p.values) as (keyof RolloutPresetDef['values'])[]).every(
      (k) => norm(p.values[k]) === norm(policy[k]),
    ),
  )
  return hit ? hit.id : null
}

// ref: 5298a1f5de48
