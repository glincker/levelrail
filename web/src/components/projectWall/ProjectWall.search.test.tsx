import { describe, expect, it } from 'vitest'
import { searchProjects } from './projectSearch'

const projects = [
  { id: 'p1', name: 'Shop' },
  { id: 'p2', name: 'Blog' },
]
const members = [
  { name: 'checkout-api', project_id: 'p1' },
  { name: 'blog-db', project_id: 'p2' },
  { name: 'stray' },
]

describe('searchProjects', () => {
  it.each([
    ['', ['p1', 'p2']],
    ['sho', ['p1']],
    ['Checkout', ['p1']],
    ['blog-db', ['p2']],
    ['stray', []],
  ])('finds projects for %j', (query, ids) => {
    expect(searchProjects(projects, query, members).map((p) => p.id)).toEqual(
      ids,
    )
  })
})
