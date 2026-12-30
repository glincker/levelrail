import { describe, expect, it } from 'vitest'
import { parseMonitorTarget } from './monitorTarget'

describe('parseMonitorTarget', () => {
  it.each([
    ['https://x.example/y', 'http', '', ''],
    ['db:5432', 'tcp', 'db', '5432'],
    ['tcp://db.lan:6379', 'tcp', 'db.lan', '6379'],
    ['example.com:443', 'tls', 'example.com', '443'],
    ['tls://example.com', 'tls', 'example.com', '443'],
    ['[2001:db8::1]:22', 'tcp', '2001:db8::1', '22'],
    ['example.com', 'ping', 'example.com', ''],
    ['10.0.0.1', 'ping', '10.0.0.1', ''],
    ['::1', 'ping', '::1', ''],
  ])('reads %s', (text, kind, host, port) => {
    expect(parseMonitorTarget(text)).toMatchObject({ kind, host, port })
  })

  it.each([
    '',
    'hello',
    'two words',
    'postgres://u:p@h/db',
    'https://u:p@example.com',
    'h:0',
    'h:70000',
    'tcp://db',
    'example.com/path',
  ])('refuses %j', (text) => {
    expect(parseMonitorTarget(text)).toBeNull()
  })
})
