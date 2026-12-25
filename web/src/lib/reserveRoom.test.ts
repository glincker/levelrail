import { describe, expect, it } from 'vitest'
import type { NodeReservations } from '../queries/nodeReservations'
import type { PlacementDimension } from '../types/placementDecision'
import {
  bytesToGib,
  coresToMilli,
  gibToBytes,
  milliToCores,
  nodeRoom,
  presetText,
  reservePlan,
} from './reserveRoom'

const GIB = 1024 ** 3

const policy = {
  cpu_overcommit_percent: 200,
  memory_overcommit_percent: 100,
  min_free_disk_percent: 10,
  reject_unknown: false,
}

const dim = (
  name: PlacementDimension['name'],
  allocatable: number | null,
  requested: number,
): PlacementDimension => ({
  name,
  allocatable,
  requested,
  need: 0,
  free: allocatable === null ? null : allocatable - requested,
  shortfall: 0,
})

describe('unit conversion', () => {
  it('reads cores and GiB, with a dot or a comma', () => {
    expect(coresToMilli('0.5')).toBe(500)
    expect(coresToMilli('1,25')).toBe(1250)
    expect(gibToBytes('2')).toBe(2 * GIB)
    expect(gibToBytes(' ')).toBe(0)
  })

  it('refuses text, signs and exponents', () => {
    for (const bad of ['two', '-1', '1e3', '.', '1.2.3', '9'.repeat(20)]) {
      expect(gibToBytes(bad)).toBeNull()
    }
  })

  it('keeps an amount set in the terminal when it is edited', () => {
    const bytes = 100 * 1024 ** 2
    expect(gibToBytes(bytesToGib(bytes))).toBe(bytes)
    expect(coresToMilli(milliToCores(333))).toBe(333)
  })

  it('rounds presets down', () => {
    expect(presetText({ cpu: 4000, memory: 7.76 * GIB }, 10)).toEqual({
      cpu: '0.4',
      memory: '0.77',
    })
  })
})

describe('nodeRoom', () => {
  it('takes the overcommit out of the size the limit applies to', () => {
    const room = nodeRoom(
      [dim('cpu', 8000, 1000), dim('memory', 8 * GIB, 6 * GIB)],
      policy,
    )
    expect(room.capacity).toEqual({ cpu: 4000, memory: 8 * GIB })
    expect(room.free).toEqual({ cpu: 7000, memory: 2 * GIB })
  })

  it('is unknown while the server has not reported its size', () => {
    const room = nodeRoom([dim('cpu', 8000, 0), dim('memory', null, 0)], policy)
    expect(room).toEqual({ capacity: null, free: null })
  })
})

describe('reservePlan', () => {
  const data: NodeReservations = {
    node_id: 'nd_1',
    reservations: [
      {
        node_id: 'nd_1',
        purpose: 'import',
        cpu_milli: 1000,
        memory_bytes: 2 * GIB,
      },
    ],
    cpu_milli_reserved: 1000,
    memory_bytes_reserved: 2 * GIB,
    max_percent: 50,
  }
  const room = {
    capacity: { cpu: 4000, memory: 8 * GIB },
    free: { cpu: 500, memory: 4 * GIB },
  }

  it('counts a replaced entry once', () => {
    const plan = reservePlan(data, room, 'import', {
      cpu: 1000,
      memory: 4 * GIB,
    })
    expect(plan.total).toEqual({ cpu: 1000, memory: 4 * GIB })
    expect(plan.after).toEqual({ cpu: 500, memory: 2 * GIB })
    expect(plan.overLimit).toBe(false)
  })

  it('adds a new entry to the total and stops over the limit', () => {
    const plan = reservePlan(data, room, 'backup', { cpu: 0, memory: 3 * GIB })
    expect(plan.replaced).toBeUndefined()
    expect(plan.overLimit).toBe(true)
  })

  it('flags more than what is free', () => {
    const plan = reservePlan(data, room, 'backup', { cpu: 600, memory: 0 })
    expect(plan.overLimit).toBe(false)
    expect(plan.overFree).toBe(true)
  })
})
