import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { ORG_BANNER_IDS } from './orgPresets'

const css = readFileSync(resolve(__dirname, '../styles/orgBanner.css'), 'utf8')

describe('org banner presets', () => {
  it('styles every preset id with a flat pattern and no blobs or grain', () => {
    for (const id of ORG_BANNER_IDS) {
      expect(css).toContain(`[data-org-banner='${id}']`)
    }
    expect(css).not.toContain('--org-grain')
    expect(css).not.toContain('--org-b1')
  })
})
