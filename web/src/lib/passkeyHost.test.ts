import { describe, expect, it } from 'vitest'
import { passkeyBlock } from './passkeyHost'

const on = { passkeys: true, passkey_rp_id: 'dash.example.com' }

describe('passkeyBlock', () => {
  it.each([
    ['options still loading', undefined, 'x.test', true, null],
    ['no url', { passkeys: false }, 'x.test', true, 'no_url'],
    [
      'ip address',
      { passkeys: false, passkey_off_reason: 'ip_address' },
      '203.0.113.7',
      false,
      'ip_address',
    ],
    ['same host', on, 'DASH.example.com', true, null],
    ['subdomain', on, 'a.dash.example.com', true, null],
    ['other host', on, '127.0.0.1', true, 'other_host'],
    ['suffix lookalike', on, 'evildash.example.com', true, 'other_host'],
    ['plain http', on, 'dash.example.com', false, 'insecure'],
  ] as const)('%s', (_name, options, host, secure, want) => {
    expect(passkeyBlock(options, host, secure)).toBe(want)
  })
})
