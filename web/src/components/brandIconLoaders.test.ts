import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { BRAND_ICON_NAMES } from './BrandIcon'
import { BRAND_ICON_LOADERS } from './brandIconLoaders'

const pkgDir = resolve(process.cwd(), 'node_modules/@thesvg/react')
const source = readFileSync(
  resolve(process.cwd(), 'src/components/brandIconLoaders.ts'),
  'utf8',
)
const slugs = [...source.matchAll(/import\('@thesvg\/react\/([^']+)'\)/g)].map(
  (m) => m[1],
)

describe('brand icon loader map', () => {
  it('has a loader for every brand name and nothing extra', () => {
    expect(Object.keys(BRAND_ICON_LOADERS).sort()).toEqual(
      [...BRAND_ICON_NAMES].sort(),
    )
    expect(slugs.length).toBe(BRAND_ICON_NAMES.length)
  })

  it('points every slug at a file the installed package ships', () => {
    const missing = slugs.filter(
      (s) => !existsSync(resolve(pkgDir, 'dist', `${s}.js`)),
    )
    expect(missing).toEqual([])
  })

  it('exposes a default export in each shipped icon module', () => {
    const noDefault = slugs.filter(
      (s) =>
        !/export\s*\{[^}]*\bas default\b|export default/.test(
          readFileSync(resolve(pkgDir, 'dist', `${s}.js`), 'utf8'),
        ),
    )
    expect(noDefault).toEqual([])
  })

  it('maps the cloud providers that used to show the neutral glyph', () => {
    for (const n of [
      'oracle',
      'scaleway',
      'alibaba',
      'alibaba-cloud',
      'tencent',
    ])
      expect(BRAND_ICON_NAMES).toContain(n)
  })
})
