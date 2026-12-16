import { spawnSync } from 'node:child_process'
import { join } from 'node:path'
import { expect, it } from 'vitest'

// Replaces the old compile-time resource map: a t() key that en does not define fails here.
it('every literal or template-prefix t() key exists in locales/en', () => {
  const script = join(process.cwd(), 'src/i18n/checkUsedKeys.mjs')
  const res = spawnSync(process.execPath, [script], { encoding: 'utf8' })
  expect(res.stderr, 'Add the key to locales/en or fix the typo').toBe('')
  expect(res.status).toBe(0)
})
