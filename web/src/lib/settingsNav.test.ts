import { readdirSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { settingsNavSections } from './settingsNav'

// Settings route files that only redirect elsewhere and so have no nav entry.
const REDIRECT_ONLY = new Set([
  'certificates',
  'cloudflare',
  'import-platform',
  'integrations',
  'janitor',
])

describe('settings registry', () => {
  it('lists every settings route file once', () => {
    const dir = join(__dirname, '..', 'routes', 'settings')
    const pages = readdirSync(dir)
      .filter((f) => f.endsWith('.tsx') && !f.endsWith('.test.tsx'))
      .map((f) => f.replace(/\.tsx$/, ''))
      .filter((n) => n !== 'index' && !REDIRECT_ONLY.has(n))
    const listed = settingsNavSections.flatMap((s) => s.items.map((i) => i.to))
    for (const page of pages) {
      expect(listed, page).toContain(`/settings/${page}`)
    }
    expect(new Set(listed).size).toBe(listed.length)
  })
})
