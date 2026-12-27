import { describe, expect, it } from 'vitest'
import { repoSearchTerm } from './gitRepoOptions'

describe('repoSearchTerm', () => {
  it.each([
    ['  shop ', 'shop'],
    ['acme/shop', 'acme/shop'],
    ['https://github.com/acme/shop', 'acme/shop'],
    ['https://github.com/acme/shop.git', 'acme/shop'],
    ['git@github.com:acme/shop.git', 'acme/shop'],
    ['github.com/acme/shop/tree/main/web', 'acme/shop'],
    ['https://gitlab.com/group/sub/shop/-/tree/main?ref=x', 'group/sub/shop'],
    ['https://dev.azure.com/org/Proj/_git/shop', 'proj/shop'],
    ['https://git.example.com/projects/KEY/repos/shop/browse', 'key/shop'],
    ['https://github.com', 'https://github.com'],
  ])('reads %s as %s', (input, want) => {
    expect(repoSearchTerm(input)).toBe(want)
  })
})
