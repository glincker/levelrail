import { describe, expect, it } from 'vitest'
import { appDeepLink, needsInsecureHttp } from './appDeepLink'

const WINDOWS = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)'
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)'
const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)'
const LINUX = 'Mozilla/5.0 (X11; Linux x86_64)'

describe('appDeepLink', () => {
  it('uses the scheme of each desktop system and only the host', () => {
    const url = 'https://panel.example.com:8443/x?code=SECRET'
    expect(appDeepLink(url, WINDOWS)).toBe(
      'lrail://connect/panel.example.com:8443',
    )
    expect(appDeepLink(url, MAC)).toBe(
      'levelrail://connect/panel.example.com:8443',
    )
  })

  it('is hidden elsewhere and without https', () => {
    expect(appDeepLink('https://panel.example.com', LINUX)).toBeNull()
    expect(appDeepLink('https://panel.example.com', IPHONE)).toBeNull()
    expect(appDeepLink('http://203.0.113.5:18080', MAC)).toBeNull()
  })

  it('is hidden for hosts the app refuses', () => {
    for (const host of [
      '[2001:db8::1]',
      'b\u00fccher.example.com',
      'my_server.example.com',
      'panel.example.com.',
    ]) {
      expect(appDeepLink(`https://${host}`, MAC)).toBeNull()
    }
  })

  it('flags plain http that is not loopback', () => {
    expect(needsInsecureHttp('http://203.0.113.5:18080')).toBe(true)
    expect(needsInsecureHttp('http://localhost:8080')).toBe(false)
    expect(needsInsecureHttp('https://panel.example.com')).toBe(false)
  })
})
