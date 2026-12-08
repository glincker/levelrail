import { describe, expect, it } from 'vitest'
import { fillIfEmpty, pickBackupTarget, subdomainFor } from './formPrefill'

describe('formPrefill', () => {
  it('builds a subdomain under the base domain', () => {
    expect(subdomainFor('Blog', '*.apps.example.com')).toBe(
      'blog.apps.example.com',
    )
    expect(subdomainFor('blog', '')).toBe('')
  })
  it('never overwrites user input', () => {
    expect(fillIfEmpty('mine.dev', 'x.y')).toBe('mine.dev')
    expect(fillIfEmpty('  ', 'x.y')).toBe('x.y')
  })
  it('ignores a remembered target that no longer exists', () => {
    expect(pickBackupTarget([{ id: 'a' }], 'b')).toBe('')
    expect(pickBackupTarget([{ id: 'a' }], 'a')).toBe('a')
  })
})
