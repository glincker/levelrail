import { describe, expect, it } from 'vitest'
import { usedBy, type OwnCert } from './tlsLibrary'

const cert = (hosts: string[]): OwnCert =>
  ({ id: 'c1', name: 'wildcard', served_hosts: hosts }) as OwnCert

describe('usedBy', () => {
  it('splits the dashboard host from app hosts', () => {
    expect(usedBy(cert(['Home.corp', 'a.home.corp']), 'home.corp')).toEqual({
      dashboard: true,
      apps: 1,
    })
  })
  it('counts only apps when the dashboard is elsewhere or unset', () => {
    expect(usedBy(cert(['a.home.corp']), 'other.corp')).toEqual({
      dashboard: false,
      apps: 1,
    })
    expect(usedBy(cert([]), undefined)).toEqual({ dashboard: false, apps: 0 })
  })
})
