import type { Snapshot, SnapshotChangeItem } from '../../types/timeMachine'

const NAMED_CHANGES = 3
const NAMED_ACTORS = 2

export interface RowSentence {
  actors: string[]
  moreActors: number
  changes: SnapshotChangeItem[]
  moreChanges: number
}

// What a timeline row says: who, then the first few resources and how many more.
export function rowSentence(snapshot: Snapshot): RowSentence {
  const actors = [
    ...new Set((snapshot.causes ?? []).map((c) => c.actor).filter(Boolean)),
  ]
  const { added, changed, removed, items } = snapshot.changes
  const changes = (items ?? []).slice(0, NAMED_CHANGES)
  return {
    actors: actors.slice(0, NAMED_ACTORS),
    moreActors: Math.max(0, actors.length - NAMED_ACTORS),
    changes,
    moreChanges: Math.max(0, added + changed + removed - changes.length),
  }
}

export function matchesResource(snapshot: Snapshot, query: string): boolean {
  const needle = query.trim().toLowerCase()
  if (!needle) return true
  return (snapshot.changes.items ?? []).some((i) =>
    i.name.toLowerCase().includes(needle),
  )
}

// Grouped by the reader's local day, keeping the server's newest first order.
export function groupByDay(
  snapshots: Snapshot[],
): { day: string; items: Snapshot[] }[] {
  const groups: { day: string; items: Snapshot[] }[] = []
  for (const s of snapshots) {
    const day = new Date(s.at).toDateString()
    const last = groups.at(-1)
    if (last?.day === day) last.items.push(s)
    else groups.push({ day, items: [s] })
  }
  return groups
}

const KEPT_KINDS = {
  domains: 'domain',
  volumes: 'volume',
  labels: 'label',
  tags: 'tag',
  env: 'env',
  secretEnv: 'env',
  secretRefs: 'secretRef',
  connections: 'connection',
} as const

// Plan paths look like domains[shop.example.com] or volumes.data.
export function keptEntry(path: string) {
  const match = /^(\w+)(?:\[(.*)\]|\.(.*))$/.exec(path)
  const top = match?.[1] ?? ''
  const value = match?.[2] ?? match?.[3] ?? ''
  if (!value || !Object.hasOwn(KEPT_KINDS, top)) return null
  return { kind: KEPT_KINDS[top as keyof typeof KEPT_KINDS], value }
}

// ref: 34dcb6f3c5d8
