import { readdirSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { DOCTOR_SETTING_KEYS } from './doctorSettings'

const internal = resolve(process.cwd(), '..', 'internal')

function goSource(dir: string): string {
  return readdirSync(join(internal, dir))
    .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
    .map((f) => readFileSync(join(internal, dir, f), 'utf8'))
    .join('\n')
}

describe('doctor setting keys', () => {
  it('names only codes that Doctor explains and keys the server defines', () => {
    const explain = readFileSync(join(internal, 'fixit', 'explain.go'), 'utf8')
    const settings = goSource('runtimesettings') + goSource('api')

    for (const [code, keys] of Object.entries(DOCTOR_SETTING_KEYS)) {
      expect(explain).toContain(`ex("${code}"`)
      for (const key of keys) expect(settings).toContain(`"${key}"`)
    }
  })
})
