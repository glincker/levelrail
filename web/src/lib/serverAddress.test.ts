import { describe, expect, it } from 'vitest'
import { isKnownAddress, serverBase, serverUrl } from './serverAddress'

describe('serverBase', () => {
  it('prefers a saved http or https address', () => {
    expect(serverBase('https://lr.example.com/')).toBe('https://lr.example.com')
    expect(serverBase('http://10.0.0.5:8080')).toBe('http://10.0.0.5:8080')
  })

  it('falls back to the page origin', () => {
    for (const value of [undefined, '', 'lr.example.com']) {
      expect(serverBase(value)).toBe(window.location.origin)
    }
    expect(serverBase('ftp://lr.example.com')).toBe(window.location.origin)
  })
})

describe('isKnownAddress', () => {
  it.each([
    ['https://lr.example.com', true],
    ['https://lr.example.com:8443', true],
    ['http://203.0.113.5:8080', false],
    ['http://[2001:db8::1]:8080', false],
    ['http://localhost:8080', false],
    ['http://nas:8080', false],
    ['not a url', false],
  ])('%s is %s', (base, want) => {
    expect(isKnownAddress(base)).toBe(want)
  })
})

describe('serverUrl', () => {
  it('joins paths and keeps full addresses', () => {
    const base = 'https://lr.example.com'
    expect(serverUrl(base, '/hooks/a')).toBe(`${base}/hooks/a`)
    expect(serverUrl(base, 'hooks/a')).toBe(`${base}/hooks/a`)
    expect(serverUrl(base, 'http://other.test/x')).toBe('http://other.test/x')
    expect(serverUrl(base, '')).toBe('')
  })
})
