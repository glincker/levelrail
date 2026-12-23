import { describe, expect, it } from 'vitest'
import { projectPathWithId, resolveProjectRef } from './projectRef'
import type { ProjectResource } from '../types/projectDetail'

const projects = [
  { id: 'prj_1', name: 'shop' },
  { id: 'prj_2', name: 'blog' },
] as ProjectResource[]

describe('resolveProjectRef', () => {
  it('maps a name to its id', () => {
    expect(resolveProjectRef(projects, 'blog')).toBe('prj_2')
  })
  it('leaves ids and unknown refs alone', () => {
    expect(resolveProjectRef(projects, 'prj_1')).toBeNull()
    expect(resolveProjectRef(projects, 'nope')).toBeNull()
  })
  it('leaves a name two projects share unresolved', () => {
    const dup = [
      ...projects,
      { id: 'prj_3', name: 'blog' },
    ] as ProjectResource[]
    expect(resolveProjectRef(dup, 'blog')).toBeNull()
  })
  it('keeps the sub path', () => {
    expect(projectPathWithId('/projects/shop/canvas', 'shop', 'prj_1')).toBe(
      '/projects/prj_1/canvas',
    )
  })
})
