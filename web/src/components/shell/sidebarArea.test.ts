import { describe, expect, it } from 'vitest'
import { sidebarArea } from './sidebarArea'

describe('sidebarArea', () => {
  it('keeps the settings sidebar on an organization detail page', () => {
    expect(sidebarArea('/organizations/org_default')).toBe('settings')
  })
})
