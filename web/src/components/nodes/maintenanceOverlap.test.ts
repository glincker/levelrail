import { describe, expect, it } from 'vitest'
import type { NodeMaintenanceWindow } from '../../queries/nodeMaintenance'
import { overlappingNodeIds } from './maintenanceOverlap'

const at = (iso: string) => Date.parse(iso)

const other = (
  starts_at: string,
  ends_at: string,
  weekly = false,
  node_id = 'n2',
): NodeMaintenanceWindow => ({
  id: 'w',
  node_id,
  starts_at,
  ends_at,
  weekly,
  drain: false,
  state: 'pending',
  created_at: starts_at,
})

const candidate = (start: string, end: string, weekly = false) => ({
  start: at(start),
  end: at(end),
  weekly,
})

describe('overlappingNodeIds', () => {
  const night = other('2030-01-01T01:00:00Z', '2030-01-01T03:00:00Z')

  it.each([
    ['2030-01-01T02:00:00Z', '2030-01-01T04:00:00Z', ['n2']],
    ['2030-01-01T03:00:00Z', '2030-01-01T04:00:00Z', []],
    ['2030-01-08T02:00:00Z', '2030-01-08T04:00:00Z', []],
  ])('compares one off windows from %s', (start, end, want) => {
    expect(overlappingNodeIds(candidate(start, end), [night], 'n1')).toEqual(
      want,
    )
  })

  it('follows weekly windows into later weeks only', () => {
    const weekly = other('2030-01-01T01:00:00Z', '2030-01-01T03:00:00Z', true)
    const later = candidate('2030-01-15T02:00:00Z', '2030-01-15T04:00:00Z')
    const earlier = candidate('2029-12-25T02:00:00Z', '2029-12-25T04:00:00Z')

    expect(overlappingNodeIds(later, [weekly], 'n1')).toEqual(['n2'])
    expect(overlappingNodeIds(earlier, [weekly], 'n1')).toEqual([])
    expect(
      overlappingNodeIds({ ...earlier, weekly: true }, [night], 'n1'),
    ).toEqual(['n2'])
  })

  it('ignores this server and lists each other server once', () => {
    const now = candidate('2030-01-01T01:30:00Z', '2030-01-01T02:00:00Z')
    const same = other(
      '2030-01-01T01:00:00Z',
      '2030-01-01T03:00:00Z',
      false,
      'n1',
    )

    expect(overlappingNodeIds(now, [same, night, night], 'n1')).toEqual(['n2'])
  })
})
