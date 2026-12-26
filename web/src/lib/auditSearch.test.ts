import { describe, expect, it } from 'vitest'
import { linkFilterSearch } from './auditRange'
import { resourceFromPath } from './auditLabels'

describe('linkFilterSearch', () => {
  it('writes chip filters under their URL names and clears unset ones', () => {
    expect(linkFilterSearch({ agent: 'bot', action: 'device_login' })).toEqual({
      agent: 'bot',
      agent_id: undefined,
      action: 'device_login',
      path: undefined,
    })
  })
})

describe('resourceFromPath', () => {
  it('names the app or database a row touched', () => {
    expect(resourceFromPath('/api/v1/apps/shop/deploy')).toEqual({
      kind: 'app',
      name: 'shop',
    })
    expect(resourceFromPath('/api/v1/databases/main')).toEqual({
      kind: 'database',
      name: 'main',
    })
  })

  it('ignores collection routes and other paths', () => {
    expect(resourceFromPath('/api/v1/apps')).toBeNull()
    expect(resourceFromPath('/api/v1/apps/bulk')).toBeNull()
    expect(resourceFromPath('/api/v1/databases/upgrade-summary')).toBeNull()
    expect(resourceFromPath('/api/v1/tokens/t1')).toBeNull()
  })
})
