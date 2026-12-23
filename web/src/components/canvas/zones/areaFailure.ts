import type { FailureSimulation } from '../../../types/placementDecision'
import type { ZoneServer } from './zoneModel'

export interface Outcome {
  key: string
  name: string
  state: 'stays' | 'goesToo' | 'moves'
  // Target server, or the refusal reason when it stays.
  detail: string
}

// The API can only fail one zone label or one node; use the zone when it is exactly this area.
export function exactZone(
  lost: readonly ZoneServer[],
  all: readonly ZoneServer[],
): string | null {
  const zone = lost[0]?.node?.zone
  if (!zone) return null
  const inArea = new Set(lost.map((s) => s.id))
  const exact = all.every((s) => (s.node?.zone === zone) === inArea.has(s.id))
  return exact ? zone : null
}

const RANK = { stays: 0, goesToo: 1, moves: 2 }

// What stays down leads. A target that is lost too is no rescue.
export function outcomes(
  sims: readonly FailureSimulation[],
  lostIds: ReadonlySet<string>,
): Outcome[] {
  return sims
    .flatMap((sim) =>
      sim.placed.map((p): Outcome => {
        const key = `${p.from_node_id ?? ''}:${p.name}`
        const base = { key, name: p.name }
        if (p.unplaced) return { ...base, state: 'stays', detail: p.unplaced }
        const detail = p.node_name ?? p.node_id ?? ''
        const state = lostIds.has(p.node_id ?? '') ? 'goesToo' : 'moves'
        return { ...base, state, detail }
      }),
    )
    .sort((a, b) => RANK[a.state] - RANK[b.state])
}

// ref: 7a9b24e781ea
