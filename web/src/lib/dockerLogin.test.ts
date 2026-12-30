import { describe, expect, it } from 'vitest'
import { dockerLoginProblem, parseDockerLogin } from './dockerLogin'

const auth = btoa('me:tok:en')

describe('parseDockerLogin', () => {
  it.each([
    ['docker login ghcr.io -u me -p TOKEN', 'ghcr.io', 'me', 'TOKEN'],
    ['docker login -u=me --password=TOKEN', 'docker.io', 'me', 'TOKEN'],
    ['sudo docker login --username me -p "TOKEN" x.io', 'x.io', 'me', 'TOKEN'],
    [
      'echo $T | docker login ghcr.io -u me --password-stdin',
      'ghcr.io',
      'me',
      '',
    ],
    ['docker login ghcr.io -u me -p $TOKEN', 'ghcr.io', 'me', ''],
    [`{"auths":{"ghcr.io":{"auth":"${auth}"}}}`, 'ghcr.io', 'me', 'tok:en'],
    [
      `"auths": {"https://index.docker.io/v1/": {"auth": "${auth}"}}`,
      'docker.io',
      'me',
      'tok:en',
    ],
  ])('reads %s', (text, host, username, password) => {
    expect(parseDockerLogin(text)).toEqual({ host, username, password })
  })

  it.each([
    ['', null],
    ['docker login', null],
    ['docker pull nginx', null],
    ['docker login a.io b.io', null],
    ['{"auths": {', null],
    [
      `{"auths":{"a.io":{"auth":"${auth}"},"b.io":{"auth":"${auth}"}}}`,
      'several',
    ],
    ['{"auths":{"ghcr.io":{}},"credsStore":"desktop"}', 'keychain'],
    ['{"credsStore":"osxkeychain"}', 'keychain'],
    ['{"auths":{"ghcr.io":{"auth":"!!!"}}}', 'unreadable'],
  ])('refuses %s', (text, why) => {
    expect(parseDockerLogin(text)).toBeNull()
    expect(dockerLoginProblem(text)).toBe(why)
  })
})
