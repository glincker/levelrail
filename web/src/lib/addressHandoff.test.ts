import { beforeEach, describe, expect, it } from 'vitest'
import { handoffUrl } from './addressHandoff'
import { setStoredUsername } from './authStore'
import { adoptRun, readRun, writeRun } from './onboardingRun'

const run = { intent: 'ready', app: { name: 'blog', at: 5 } } as const

beforeEach(() => {
  window.localStorage.clear()
  setStoredUsername('ada@example.com')
})

describe('handoffUrl', () => {
  it('keeps the one-time token in the fragment and off the query', () => {
    const url = new URL(
      handoffUrl(
        'https://panel.example.com',
        run,
        'http://203.0.113.10:8080/login#link=s3cret',
      ),
    )
    expect(url.origin).toBe('https://panel.example.com')
    expect(url.hash).toBe('#link=s3cret')
    expect(url.search).not.toContain('s3cret')
    expect(url.searchParams.get('redirect')).toBe(
      '/welcome?intent=ready&app=blog&at=5',
    )
  })

  it('leads to a plain sign-in without a link', () => {
    expect(handoffUrl('https://panel.example.com', {})).toBe(
      'https://panel.example.com/login?redirect=%2Fwelcome',
    )
  })
})

describe('adoptRun', () => {
  it('takes the answers over on a browser that has none', () => {
    adoptRun({ intent: 'ready', app: 'blog', at: 5 })
    expect(readRun()).toEqual(run)
  })

  it('keeps answers this browser already has', () => {
    writeRun({ intent: 'code' })
    adoptRun({ intent: 'ready', app: 'blog', at: 5 })
    expect(readRun()).toEqual({ intent: 'code' })
  })

  it('drops values it does not know', () => {
    adoptRun({ intent: 'other', app: '../x', at: 5 })
    adoptRun({ app: 'blog', at: 'soon' })
    expect(readRun()).toEqual({})
  })
})
