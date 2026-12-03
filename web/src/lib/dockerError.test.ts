import { describe, expect, it } from 'vitest'
import { decodeDockerError, describeDockerError } from './dockerError'

const raw =
  'docker: ping: Get "http://%2FUsers%2Fme%2Fdocker-guard.sock/_ping": context deadline exceeded'

describe('describeDockerError', () => {
  it('decodes the socket path', () => {
    expect(decodeDockerError(raw)).toContain('/Users/me/docker-guard.sock')
  })
  it('maps a deadline to timeout', () => {
    expect(describeDockerError(raw).kind).toBe('timeout')
  })
  it('maps a missing socket or refusal to notRunning', () => {
    expect(
      describeDockerError(
        'dial unix /var/run/docker.sock: no such file or directory',
      ).kind,
    ).toBe('notRunning')
    expect(describeDockerError('dial tcp: connection refused').kind).toBe(
      'notRunning',
    )
  })
  it('falls back to other and unknown', () => {
    expect(describeDockerError('boom').kind).toBe('other')
    expect(describeDockerError(undefined).kind).toBe('unknown')
  })
  it('keeps malformed escapes', () => {
    expect(decodeDockerError('bad %E0%A4%A end')).toBe('bad %E0%A4%A end')
  })
})
