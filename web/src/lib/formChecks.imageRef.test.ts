import { describe, expect, it } from 'vitest'
import { imageRefProblem } from './formChecks'

describe('imageRefProblem', () => {
  it('accepts references and pasted pull commands', () => {
    for (const ok of [
      '',
      'nginx',
      'ghcr.io/you/app:v1.2',
      'docker pull nginx',
    ]) {
      expect(imageRefProblem(ok)).toBeNull()
    }
  })

  it('refuses what docker cannot pull', () => {
    for (const bad of ['Nginx', 'nginx latest', 'http://x/y', 'app:']) {
      expect(imageRefProblem(bad)).toBe('image.format')
    }
  })
})
