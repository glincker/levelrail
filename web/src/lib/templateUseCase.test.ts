import { describe, expect, it } from 'vitest'
import type { ServiceTemplateListItem } from '../queries/serviceTemplates'
import {
  ALL_CATEGORIES,
  filterTemplates,
  sortTemplates,
} from './templateCatalogView'

const tpl = (name: string, slogan: string): ServiceTemplateListItem => ({
  id: name.toLowerCase(),
  name,
  slogan,
  category: 'Other',
  documentation_url: '',
  requires_configuration: false,
})

describe('use case search', () => {
  const list = [
    tpl('Outline', 'Team knowledge base'),
    tpl('Gitea', 'Git hosting'),
    tpl('Wiki.js', 'Modern pages'),
  ]

  it('finds entries described in other words, ranked after name matches', () => {
    const found = filterTemplates(list, 'wiki', ALL_CATEGORIES)
    expect(
      sortTemplates(found, 'relevance', 'wiki').map((t) => t.name),
    ).toEqual(['Wiki.js', 'Outline'])
  })

  it('leaves unknown words to plain matching', () => {
    expect(filterTemplates(list, 'hosting', ALL_CATEGORIES)).toHaveLength(1)
  })
})
