import { describe, expect, it } from 'vitest'
import { isAppName } from './appName'
import { validateAppName } from './repoImport'

describe('isAppName', () => {
  it('refuses names the server refuses', () => {
    for (const bad of ['', '1app', '-app', 'My App', ' app', 'app-pr-2']) {
      expect(isAppName(bad)).toBe(false)
    }
    expect(isAppName('app1')).toBe(true)
  })

  it('applies to the repo import name', () => {
    expect(validateAppName('1app', new Set())).toBe('format')
    expect(validateAppName('app1', new Set())).toBeNull()
  })
})
