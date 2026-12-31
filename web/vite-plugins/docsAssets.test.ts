import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { referencedDocRasters } from './docsAssets.js'

describe('referencedDocRasters', () => {
  it('leaves the marketing rasters of the real docs out of the build', () => {
    const marketing = [...referencedDocRasters()].filter((rel) =>
      /^(og-home\.png|brand\/social\/|og\/)/.test(rel),
    )
    expect(marketing).toEqual([])
  })

  it('keeps only rasters reachable from markdown images and source literals', () => {
    const root = mkdtempSync(path.join(tmpdir(), 'docs-assets-'))
    const docs = path.join(root, 'docs')
    const src = path.join(root, 'src')
    mkdirSync(path.join(docs, 'design'), { recursive: true })
    mkdirSync(src)
    writeFileSync(
      path.join(docs, 'a.md'),
      '![x](assets/screenshots/one.png)\n![y](https://e.com/z.png)\n<img src="/assets/screenshots/html.png">',
    )
    writeFileSync(
      path.join(docs, 'design', 'b.md'),
      '![x](../assets/brand/two.jpg "t")\n![s](assets/v.svg)',
    )
    writeFileSync(
      path.join(src, 'c.ts'),
      "const u = '/docs-assets/og/three.jpg'",
    )
    expect([...referencedDocRasters(docs, src)].sort()).toEqual([
      'brand/two.jpg',
      'og/three.jpg',
      'screenshots/one.png',
    ])
  })
})
