import type { NodeReservations } from '../queries/nodeReservations'
import type {
  PlacementDimension,
  PlacementPolicy,
} from '../types/placementDecision'

const GIB = 1024 ** 3
const MILLI = 1000

// Same rule as reservationPurposeRE in internal/api/node_reservations.go.
export const PURPOSE_RE = /^[a-z0-9][a-z0-9._-]{0,39}$/

export interface Room {
  cpu: number
  memory: number
}

export interface NodeRoom {
  /** What the server checks a reservation against, null while it has not reported its size. */
  capacity: Room | null
  /** What placement can still hand out, null while unknown. */
  free: Room | null
}

/** Turns a typed amount into a whole number of units; blank is 0 and anything else unreadable is null. */
function parseAmount(text: string, unit: number): number | null {
  const s = text.trim().replace(',', '.')
  if (s === '') return 0
  if (!/^(\d+(\.\d*)?|\.\d+)$/.test(s)) return null
  const v = Math.round(Number(s) * unit)
  return Number.isSafeInteger(v) ? v : null
}

export const coresToMilli = (text: string) => parseAmount(text, MILLI)
export const gibToBytes = (text: string) => parseAmount(text, GIB)

const toText = (v: number) => (v > 0 ? String(v) : '')
export const milliToCores = (milli: number) => toText(milli / MILLI)
export const bytesToGib = (bytes: number) => toText(bytes / GIB)

/** A share of the server as form text, rounded down so it never exceeds the share. */
export function presetText(capacity: Room, percent: number) {
  const gib = (capacity.memory * percent) / 100 / GIB
  return {
    cpu: milliToCores(Math.floor((capacity.cpu * percent) / 100)),
    memory: toText(Math.floor(gib * 100) / 100),
  }
}

/** Allocations carry the overcommitted size, but the reserve limit applies to the measured one. */
export function nodeRoom(
  dimensions: PlacementDimension[],
  policy: PlacementPolicy,
): NodeRoom {
  const cpu = dimensions.find((d) => d.name === 'cpu')
  const memory = dimensions.find((d) => d.name === 'memory')
  if (!cpu || !memory) return { capacity: null, free: null }
  if (cpu.allocatable === null || memory.allocatable === null) {
    return { capacity: null, free: null }
  }
  const measured = (alloc: number, percent: number) =>
    Math.ceil((alloc * 100) / (percent || 100))
  return {
    capacity: {
      cpu: measured(cpu.allocatable, policy.cpu_overcommit_percent),
      memory: measured(memory.allocatable, policy.memory_overcommit_percent),
    },
    free: {
      cpu: cpu.allocatable - cpu.requested,
      memory: memory.allocatable - memory.requested,
    },
  }
}

export function reserveLimit(capacity: Room, maxPercent: number): Room {
  return {
    cpu: Math.floor((capacity.cpu * maxPercent) / 100),
    memory: Math.floor((capacity.memory * maxPercent) / 100),
  }
}

/** Effect of saving `next` under `purpose`: PUT replaces an entry with that name. */
export function reservePlan(
  data: NodeReservations,
  room: NodeRoom,
  purpose: string,
  next: Room,
) {
  const replaced = data.reservations.find((r) => r.purpose === purpose)
  const old = {
    cpu: replaced?.cpu_milli ?? 0,
    memory: replaced?.memory_bytes ?? 0,
  }
  const total = {
    cpu: data.cpu_milli_reserved - old.cpu + next.cpu,
    memory: data.memory_bytes_reserved - old.memory + next.memory,
  }
  const limit = room.capacity
    ? reserveLimit(room.capacity, data.max_percent)
    : null
  const after = room.free
    ? {
        cpu: room.free.cpu + old.cpu - next.cpu,
        memory: room.free.memory + old.memory - next.memory,
      }
    : null
  return {
    replaced,
    total,
    limit,
    after,
    overLimit:
      limit !== null && (total.cpu > limit.cpu || total.memory > limit.memory),
    // Only a dimension this entry adds to can be what takes the last free room.
    overFree:
      after !== null &&
      ((next.cpu > old.cpu && after.cpu < 0) ||
        (next.memory > old.memory && after.memory < 0)),
  }
}

// ref: 3d015911800e
