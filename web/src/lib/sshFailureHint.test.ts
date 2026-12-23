import { describe, expect, it } from 'vitest'
import { sshFailureHint } from './sshFailureHint'

const target = { host: '10.0.0.5', user: 'ops', port: '2222' }

describe('sshFailureHint', () => {
  it('names an auth failure and gives a non interactive login check', () => {
    const h = sshFailureHint(
      'sshprovision: authenticate to 10.0.0.5:2222: ssh: unable to authenticate',
      target,
    )
    expect(h).toEqual({
      kind: 'auth',
      command: 'ssh -o BatchMode=yes ops@10.0.0.5 -p 2222 true',
    })
  })

  it('checks the port for an unreachable host', () => {
    expect(
      sshFailureHint(
        'sshprovision: dial 10.0.0.5:2222: connection refused',
        target,
      ),
    ).toEqual({ kind: 'unreachable', command: 'nc -vz 10.0.0.5 2222' })
  })

  it('leaves the command out without a target and ignores unknown reasons', () => {
    expect(sshFailureHint('install Docker: exit status 100')).toEqual({
      kind: 'docker',
      command: undefined,
    })
    expect(sshFailureHint('something new')).toBeUndefined()
  })
})
