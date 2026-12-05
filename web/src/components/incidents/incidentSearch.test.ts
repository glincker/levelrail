import { describe, expect, it } from 'vitest'
import type { Incident } from '../../types/incident'
import { filterIncidents, parseIncidentSearch } from './incidentSearch'

describe('incident search', () => {
  it('drops unknown values from the URL', () => {
    expect(
      parseIncidentSearch({ state: 'nope', source: 'alert', q: '' }),
    ).toEqual({
      state: undefined,
      source: 'alert',
      q: undefined,
      id: undefined,
    })
  })

  it('filters by state, source and title', () => {
    const list = [
      {
        id: 'a',
        title: 'Alert: disk',
        source: 'alert',
        internal_state: 'triggered',
      },
      {
        id: 'b',
        title: 'Monitor web',
        source: 'monitor',
        internal_state: 'resolved',
      },
    ] as Incident[]
    expect(
      filterIncidents(list, { source: 'alert', q: 'DISK' }).map((i) => i.id),
    ).toEqual(['a'])
    expect(filterIncidents(list, { state: 'resolved' })).toHaveLength(1)
  })
})
