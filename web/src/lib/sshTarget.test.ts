import { describe, expect, it } from 'vitest'
import { parseSshTarget, sshTargetProblem } from './sshTarget'

describe('parseSshTarget', () => {
  it.each([
    ['ssh root@203.0.113.9 -p 2222', '203.0.113.9', '2222', 'root', false],
    [
      'ssh -i ~/.ssh/k -p2200 ubuntu@box.lan',
      'box.lan',
      '2200',
      'ubuntu',
      true,
    ],
    ['ssh://deploy@box.lan:2022', 'box.lan', '2022', 'deploy', false],
    [
      'Host web\n  HostName 10.0.0.2\n  User admin\n  IdentityFile ~/.ssh/k',
      '10.0.0.2',
      '22',
      'admin',
      true,
    ],
  ])('reads %s', (text, host, port, username, keyIgnored) => {
    expect(parseSshTarget(text)).toEqual({ host, port, username, keyIgnored })
  })

  it.each([
    ['', null],
    ['hello', null],
    ['ssh root@host -p 99999', null],
    ['ssh -J jump root@host', 'route'],
    ['ssh -o ProxyCommand=nc root@host', 'route'],
    ['Host a\nHostName a.lan\nProxyJump b', 'route'],
    ['Host a\nHost b', 'several'],
  ])('refuses %j', (text, why) => {
    expect(parseSshTarget(text)).toBeNull()
    expect(sshTargetProblem(text)).toBe(why)
  })
})
