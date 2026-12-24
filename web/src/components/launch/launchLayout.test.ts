import { expect, it } from 'vitest'
import {
  arrange,
  DEFAULT_LAYOUT,
  groupByProject,
  moveTile,
  parseLayout,
  toggleHidden,
} from './launchLayout'

const tile = (id: string, projectId = '') => ({ id, projectId })
const ids = (tiles: { id: string }[]) => tiles.map((t) => t.id).join('')

it('moves a tile past its neighbour in the group and keeps unloaded ids', () => {
  const tiles = [tile('a', 'p'), tile('b'), tile('c', 'p')]
  const all = ['a', 'b', 'c']
  const saved = { ...DEFAULT_LAYOUT, order: ['z', 'a'] }

  const moved = moveTile(saved, all, ['a', 'c'], 'a', 1)
  expect(moved.order).toEqual(['z', 'c', 'b', 'a'])
  expect(ids(arrange(tiles, moved.order))).toBe('cba')
  expect(ids(arrange([...tiles, tile('new')], moved.order))).toBe('cbanew')
  expect(moveTile(moved, all, ['c', 'a'], 'a', 1)).toBe(moved)
})

it('groups by project name with unassigned tiles last', () => {
  const groups = groupByProject(
    [tile('a'), tile('b', 'p2'), tile('c', 'gone'), tile('d', 'p1')],
    new Map([
      ['p1', 'Alpha'],
      ['p2', 'Beta'],
    ]),
  )
  expect(groups.map((g) => g.projectId)).toEqual(['p1', 'p2', 'gone', ''])
})

it('hides, shows and survives damaged storage', () => {
  const hidden = toggleHidden(DEFAULT_LAYOUT, 'a')
  expect(hidden.hidden).toEqual(['a'])
  expect(toggleHidden(hidden, 'a').hidden).toEqual([])
  expect(parseLayout('{oops')).toEqual(DEFAULT_LAYOUT)
  expect(parseLayout('{"order":["a",1,"a"],"hidden":4}')).toEqual({
    ...DEFAULT_LAYOUT,
    order: ['a'],
  })
})
