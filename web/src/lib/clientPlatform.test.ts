import { describe, expect, it } from 'vitest'
import {
  platformFromLabel,
  platformFromParts,
  platformFromUserAgent,
} from './clientPlatform'

describe('clientPlatform', () => {
  it('reads the CLI user agent', () => {
    expect(
      platformFromUserAgent('levelrail-cli/v1.2.3 (darwin/arm64)'),
    ).toEqual({ os: 'mac', arch: 'appleSilicon', version: 'v1.2.3' })
    expect(
      platformFromUserAgent('levelrail-cli/dev (windows/amd64)').arch,
    ).toBe('x64')
    expect(platformFromUserAgent('curl/8.0')).toEqual({ os: 'unknown' })
  })

  it('reads labels and mobile platforms', () => {
    expect(platformFromLabel('Chrome on macOS').os).toBe('mac')
    expect(platformFromLabel('Command line client').os).toBe('unknown')
    expect(platformFromParts('ios').os).toBe('ios')
    expect(platformFromParts('other').os).toBe('unknown')
  })
})
