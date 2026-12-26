import { describe, expect, it } from 'vitest'
import { repoUrlProblem } from './formChecks'

describe('repoUrlProblem', () => {
  it('accepts http, ssh and scp forms', () => {
    for (const ok of [
      '',
      'https://github.com/you/app.git',
      'ssh://git@host/a/b',
      'git@github.com:you/app.git',
    ]) {
      expect(repoUrlProblem(ok)).toBeNull()
    }
  })

  it('flags a bare host or another scheme', () => {
    for (const bad of ['github.com/you/app', 'git://host/a', 'file:///tmp/a']) {
      expect(repoUrlProblem(bad)).toBe('repoUrl.scheme')
    }
  })
})
