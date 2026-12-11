import { describe, expect, it } from 'vitest'
import { groupByTask } from './helpTasks'

describe('groupByTask', () => {
  it('splits a category by task and keeps untasked docs under it', () => {
    const groups = groupByTask([
      { name: 'Tutorials', docs: [{ path: '/a', title: 'A' }] },
      {
        name: 'How-to guides',
        docs: [
          { path: '/b', title: 'B', task: 'Databases' },
          { path: '/c', title: 'C', task: 'Databases' },
        ],
      },
    ])
    expect(groups.map((g) => [g.name, g.docs.length])).toEqual([
      ['Tutorials', 1],
      ['Databases', 2],
    ])
  })
})
