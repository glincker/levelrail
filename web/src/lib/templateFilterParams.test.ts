import { describe, expect, it } from 'vitest'
import type { ServiceTemplateListItem } from '../queries/serviceTemplates'
import {
  EMPTY_FILTER_STATE,
  activeFilterCount,
  countMemoryBuckets,
  filterByMemory,
  memoryBucketOf,
  parseFilterSearch,
  stateFromSearch,
  stateToSearch,
} from './templateFilterParams'

const MIB = 1024 * 1024
const tpl = (id: string, mb?: number) =>
  ({
    id,
    recommended_memory_bytes: mb === undefined ? undefined : mb * MIB,
  }) as ServiceTemplateListItem

describe('memory buckets', () => {
  const list = [tpl('a', 256), tpl('b', 1024), tpl('c', 4096), tpl('d')]
  it('buckets by edge and treats unknown as no bucket', () => {
    expect(memoryBucketOf(tpl('a', 256))).toBe('small')
    expect(memoryBucketOf(tpl('b', 1024))).toBe('medium')
    expect(memoryBucketOf(tpl('c', 4096))).toBe('large')
    expect(memoryBucketOf(tpl('d'))).toBeUndefined()
  })
  it('counts and filters', () => {
    expect(countMemoryBuckets(list)).toEqual({ small: 1, medium: 1, large: 1 })
    expect(filterByMemory(list, 'medium').map((t) => t.id)).toEqual(['b'])
    expect(filterByMemory(list, undefined)).toHaveLength(4)
  })
})

describe('url params', () => {
  it('drops invalid values', () => {
    expect(
      parseFilterSearch({ arch: 'mips', mem: 'huge', sort: 'x', q: ' ' }),
    ).toEqual(
      expect.objectContaining({
        arch: undefined,
        mem: undefined,
        sort: undefined,
        q: undefined,
      }),
    )
  })
  it('round trips state and omits defaults', () => {
    const search = parseFilterSearch({
      q: 'db',
      cat: 'Databases',
      arch: 'arm64',
      mem: 'small',
      verified: 'true',
    })
    const state = stateFromSearch(search)
    expect(state.facets.arch).toBe('arm64')
    expect(state.memory).toBe('small')
    expect(state.verifiedOnly).toBe(true)
    expect(stateToSearch(state)).toEqual(expect.objectContaining(search))
    expect(activeFilterCount(state)).toBe(5)
    expect(activeFilterCount(EMPTY_FILTER_STATE)).toBe(0)
  })
})
