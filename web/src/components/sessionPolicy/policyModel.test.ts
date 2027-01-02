import { describe, expect, it } from 'vitest'
import { addressCovered, parseNetwork } from './network'
import {
  DAY,
  formatSpan,
  HOUR,
  IDLE_RANGE,
  inRange,
  INSTANCE_PROFILES,
  instanceDraftOf,
  instanceInputOf,
  LIFETIME_RANGE,
  matchInstanceProfile,
  matchProfile,
  MINUTE,
  NOTICE_RANGE,
  PROFILE_IDS,
  REMEMBER_RANGE,
  stricter,
  TEAM_PROFILES,
  teamDraftOf,
  toGo,
} from './policyModel'

describe('session policy model', () => {
  it('ships only profiles the server accepts', () => {
    for (const id of PROFILE_IDS) {
      const team = TEAM_PROFILES[id]
      const all = INSTANCE_PROFILES[id]
      expect(inRange(team.idle, IDLE_RANGE, true)).toBe(true)
      expect(inRange(team.lifetime, LIFETIME_RANGE, true)).toBe(true)
      expect(inRange(all.idle, IDLE_RANGE, true)).toBe(true)
      expect(inRange(all.lifetime, LIFETIME_RANGE)).toBe(true)
      expect(inRange(all.remember, REMEMBER_RANGE, true)).toBe(true)
      expect(inRange(all.rememberIdle, IDLE_RANGE, true)).toBe(true)
      expect(inRange(all.notice, NOTICE_RANGE)).toBe(true)
      expect(all.remember === 0 || all.remember > all.lifetime).toBe(true)
    }
  })

  it('starts a new policy from the recommendation and notices a manual change', () => {
    const draft = teamDraftOf()
    expect(matchProfile(TEAM_PROFILES, draft)).toBe('balanced')
    expect(matchProfile(TEAM_PROFILES, { ...draft, sessions: 4 })).toBeNull()
  })

  it('calls the server defaults Balanced', () => {
    const draft = instanceDraftOf({
      max_lifetime: '24h0m0s',
      idle_timeout: '8h0m0s',
      remember_days: 30,
      remember_idle: '168h0m0s',
      max_concurrent_sessions: 0,
      expiry_notice: '5m0s',
      sources: {},
      live_sessions: 0,
      live_people: 0,
    })
    expect(matchInstanceProfile(draft)).toBe('balanced')
    expect(instanceInputOf(draft).remember_idle).toBe('168h')
    expect(matchInstanceProfile({ ...draft, rememberIdle: 0 })).toBeNull()
  })

  it('writes durations the server parses and reads as people say them', () => {
    expect(toGo(90 * MINUTE)).toBe('90m')
    expect(toGo(7 * DAY)).toBe('168h')
    expect(toGo(0)).toBe('')
    expect(formatSpan(DAY, 'en')).toBe('24 hours')
    expect(formatSpan(7 * DAY, 'en')).toBe('7 days')
    expect(formatSpan(30 * MINUTE, 'en')).toBe('30 minutes')
  })

  it('treats 0 as no limit when combining', () => {
    expect(stricter(0, HOUR)).toBe(HOUR)
    expect(stricter(DAY, HOUR)).toBe(HOUR)
    expect(stricter(DAY, 0)).toBe(DAY)
  })
})

describe('allowed networks', () => {
  it.each(['203.0.113.7', '10.0.0.0/8', '2001:db8::/32', '::1', 'fc00::/7'])(
    'accepts %s',
    (text) => {
      expect(parseNetwork(text)).not.toBeNull()
    },
  )

  it.each(['10.0.0', '10.0.0.0/33', '300.1.1.1', '1::2::3', 'office', '1/2/3'])(
    'refuses %s',
    (text) => {
      expect(parseNetwork(text)).toBeNull()
    },
  )

  it('finds the address that would be locked out', () => {
    expect(addressCovered('203.0.113.7', [])).toBe(true)
    expect(addressCovered('203.0.113.7', ['10.0.0.0/8'])).toBe(false)
    expect(addressCovered('172.31.4.4', ['172.16.0.0/12'])).toBe(true)
    expect(addressCovered('172.32.0.1', ['172.16.0.0/12'])).toBe(false)
    expect(addressCovered('2001:db8::5', ['2001:db8::/32'])).toBe(true)
    expect(addressCovered('2001:db8::5', ['0.0.0.0/0'])).toBe(false)
  })
})
