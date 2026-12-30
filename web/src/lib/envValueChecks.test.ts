import { describe, expect, it } from 'vitest'
import { checkEnvValue } from './envValueChecks'

const code = (key: string, value: string, port?: number) =>
  checkEnvValue(key, value, port)?.code ?? null

describe('checkEnvValue', () => {
  it('flags loopback only on service style keys', () => {
    expect(code('DATABASE_URL', 'postgres://u:p@localhost:5432/db')).toBe(
      'localhost',
    )
    expect(code('REDIS_HOST', '127.0.0.1')).toBe('localhost')
    expect(code('LISTEN_HOST', '0.0.0.0')).toBeNull()
    expect(code('BIND_URL', 'http://0.0.0.0:80')).toBeNull()
    expect(code('OAUTH_CALLBACK_URL', 'http://localhost/cb')).toBeNull()
    expect(
      code('DATABASE_URL', 'postgres://localhost.example.com/db'),
    ).toBeNull()
    expect(code('HOST', '0.0.0.0')).toBeNull()
  })

  it('offers a clean value for quotes and whitespace', () => {
    expect(checkEnvValue('A', ' "x" ')).toEqual({
      code: 'quotes',
      cleaned: ' x ',
    })
    expect(checkEnvValue('A', 'x\n')).toEqual({
      code: 'whitespace',
      cleaned: 'x',
    })
    expect(code('A', 'say "hi"')).toBeNull()
  })

  it('leaves keys, certificates and a final newline alone', () => {
    expect(
      code('A', '-----BEGIN KEY-----\nabc\n-----END KEY-----\n'),
    ).toBeNull()
    expect(code('A', 'one\ntwo\n')).toBeNull()
    expect(checkEnvValue('A', '  one\ntwo \n')).toEqual({
      code: 'whitespace',
      cleaned: 'one\ntwo\n',
    })
  })

  it('compares PORT with the app port only when known', () => {
    expect(code('PORT', '8080', 3000)).toBe('port')
    expect(code('PORT', '3000', 3000)).toBeNull()
    expect(code('PORT', '8080')).toBeNull()
  })

  it('catches placeholders without flagging real looking values', () => {
    for (const v of ['changeme', '<your-key>', 'xxx', 'your_token_here'])
      expect(code('A', v)).toBe('placeholder')
    expect(code('A', 'https://example.com')).toBeNull()
    expect(code('A', 'sk-replaced123')).toBeNull()
    expect(code('A', '${OTHER}')).toBe('placeholder')
    expect(code('A', 'pa$word')).toBeNull()
  })
})
