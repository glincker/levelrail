import { describe, expect, it } from 'vitest'
import { classifySSHFailure } from './sshFailure'

describe('classifySSHFailure', () => {
  it.each([
    [
      'sshprovision: authenticate to h:22: ssh: handshake failed: ssh: unable to authenticate',
      'auth',
    ],
    [
      'sshprovision: authenticate to h:22: ssh: handshake failed: host key mismatch',
      'hostKey',
    ],
    ['sshprovision: dial h:22: connect: connection refused', 'unreachable'],
    ['could not read an SSH host key from the server.', 'unreachable'],
    ['user "pi" is not root and has no passwordless sudo', 'sudo'],
    ['install Docker: exit status 1', 'docker'],
    ['something else', 'other'],
  ])('%s', (message, kind) => {
    expect(classifySSHFailure(message)).toBe(kind)
  })
})
