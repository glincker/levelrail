import { describe, expect, it } from 'vitest'
import { groupForMode, mainService } from './readyApps'

describe('ready made apps', () => {
  it('starts with the apps that fit the server', () => {
    expect(groupForMode('home')).toBe('home')
    expect(groupForMode('computer')).toBe('developer')
    expect(groupForMode(undefined)).toBe('web')
  })

  it('follows the service people open, not its database', () => {
    const db = { name: 'ghost-db' }
    expect(mainService('ghost', [db, { name: 'ghost' }])?.name).toBe('ghost')
    expect(
      mainService('ghost', [db, { name: 'web', domains: ['a.example.com'] }])
        ?.name,
    ).toBe('web')
    expect(mainService('ghost', [db])?.name).toBe('ghost-db')
    expect(mainService('ghost', [])).toBeUndefined()
  })
})
