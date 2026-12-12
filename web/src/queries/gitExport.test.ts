import { describe, expect, it } from 'vitest'
import { repoFromUrl } from './gitExport'

describe('repoFromUrl', () => {
  it('reads owner/name from https and ssh remotes', () => {
    expect(repoFromUrl('https://github.com/acme/web.git')).toBe('acme/web')
    expect(repoFromUrl('git@github.com:acme/web.git')).toBe('acme/web')
    expect(repoFromUrl('')).toBe('')
  })
})
