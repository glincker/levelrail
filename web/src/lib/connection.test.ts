import { describe, expect, it } from 'vitest'
import { isInsecureRemoteConnection } from './connection'

describe('isInsecureRemoteConnection', () => {
  it.each([
    ['http:', '203.0.113.7', true],
    ['http:', 'dash.example.com', true],
    ['https:', 'dash.example.com', false],
    ['http:', 'localhost', false],
    ['http:', '127.0.0.1', false],
    ['http:', '[::1]', false],
    ['http:', '::1', false],
    ['http:', 'levelrail.localhost', false],
    ['http:', 'a.b.localhost', false],
    ['http:', '127.8.9.10', false],
    ['http:', '192.168.1.20', true],
    ['http:', '10.0.0.5', true],
    ['http:', 'notlocalhost', true],
    ['http:', 'localhost.example.com', true],
    ['http:', '127.0.0.1.sslip.io', true],
  ])('%s//%s -> %s', (protocol, hostname, want) => {
    expect(isInsecureRemoteConnection({ protocol, hostname })).toBe(want)
  })
})
