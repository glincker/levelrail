import { describe, expect, it } from 'vitest'
import { incidentMarkdown } from './incidentMarkdown'

const base = {
  title: 'API down',
  window: 'Impact 09:00 to 10:00',
  sections: [
    { title: 'Root cause', body: 'pool size' },
    { title: 'Impact', body: ' ' },
  ],
  timelineTitle: 'Timeline',
  timeline: [{ at: '09:05', author: 'ana', body: 'restarted\nrecovered' }],
  actionsTitle: 'Action items',
  actions: ['raise pool'],
}

describe('incidentMarkdown', () => {
  it('writes title, window, sections, timeline and actions', () => {
    expect(incidentMarkdown(base)).toBe(
      '# API down\n\nImpact 09:00 to 10:00\n\n## Root cause\n\npool size\n\n## Timeline\n\n- 09:05 (ana): restarted\n  recovered\n\n## Action items\n\n- raise pool\n',
    )
  })

  it('leaves empty lists out', () => {
    const text = incidentMarkdown({ ...base, timeline: [], actions: [] })
    expect(text).not.toContain('## Timeline')
    expect(text).not.toContain('## Action items')
  })
})
