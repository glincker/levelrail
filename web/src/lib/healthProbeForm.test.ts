import { describe, expect, it } from 'vitest'
import {
  probeSchema,
  statusSetError,
  toProbe,
  toProbeFieldValues,
} from './healthProbeForm'

describe('statusSetError', () => {
  it.each([
    ['200', null],
    ['200-399', null],
    ['200, 204 301-302', null],
    ['2xx', '"2xx" is not a status code or range like 200-399'],
    ['600', '"600" is not a status code or range like 200-399'],
    ['399-200', 'Range "399-200" runs backwards, write it low-high'],
  ])('%s', (input, want) => {
    expect(statusSetError(input)).toBe(want)
  })
})

describe('toProbe / toProbeFieldValues', () => {
  it('defaults follow redirects on for a probe saved before the field existed', () => {
    expect(toProbeFieldValues({ path: '/healthz' }).followRedirects).toBe(true)
  })

  it('round trips a separate check port and drops it for a command', () => {
    const values = toProbeFieldValues({ path: '/healthz', port: 9090 })
    expect(toProbe(values)?.port).toBe(9090)
    expect(
      toProbe({ ...values, useExec: true, execCommand: 'true' })?.port,
    ).toBeUndefined()
  })

  it('edits a non-shell argv as its joined words', () => {
    const values = toProbeFieldValues({ path: '', exec: ['redis-cli', 'ping'] })
    expect(values.useExec).toBe(true)
    expect(values.execCommand).toBe('redis-cli ping')
  })

  it('drops tls_skip_verify when HTTPS is off', () => {
    const values = {
      ...toProbeFieldValues({ path: '/' }),
      tlsSkipVerify: true,
      intervalSeconds: '5',
    }
    expect(toProbe(values)).toEqual({
      path: '/',
      follow_redirects: true,
      interval: 5_000_000_000,
    })
  })

  it('round trips a TCP probe', () => {
    const values = toProbeFieldValues({ path: '', tcp: true })
    expect(values.useTcp).toBe(true)
    expect(toProbe({ ...values, intervalSeconds: '2' })).toEqual({
      path: '',
      tcp: true,
      interval: 2_000_000_000,
    })
  })
})

describe('toProbe with a stored probe', () => {
  it.each([[['redis-cli', 'ping']], [['/healthcheck']]])(
    'keeps the untouched exec argv %j when only timing changes',
    (exec) => {
      const stored = { path: '', exec }
      const values = { ...toProbeFieldValues(stored), intervalSeconds: '3' }
      expect(toProbe(values, stored)).toEqual({
        path: '',
        exec,
        interval: 3_000_000_000,
      })
    },
  )

  it('wraps an edited exec command in /bin/sh -c', () => {
    const stored = { path: '', exec: ['redis-cli', 'ping'] }
    const values = {
      ...toProbeFieldValues(stored),
      execCommand: 'redis-cli -p 1 ping',
    }
    expect(toProbe(values, stored)?.exec).toEqual([
      '/bin/sh',
      '-c',
      'redis-cli -p 1 ping',
    ])
  })

  it('keeps the platform flag until the probe type changes', () => {
    const stored = { path: '/up', platform: true }
    const values = toProbeFieldValues(stored)
    expect(toProbe(values, stored)).toMatchObject({ platform: true })
    expect(toProbe({ ...values, useTcp: true }, stored)).toEqual({
      path: '',
      tcp: true,
    })
  })
})

describe('probe headers', () => {
  const stored = {
    path: '/up',
    headers: { 'X-Forwarded-Proto': 'https' },
  }

  it('round trips and drops blank rows', () => {
    const values = toProbeFieldValues(stored)
    values.headers.push({ name: '', value: '' })
    expect(toProbe(values)?.headers).toEqual(stored.headers)
  })

  it('refuses a credential header', () => {
    const values = {
      ...toProbeFieldValues(stored),
      enabled: true,
      headers: [{ name: 'Authorization', value: 'x' }],
    }
    const result = probeSchema.safeParse(values)
    expect(result.error?.issues[0]?.message).toBe('refused')
  })
})
