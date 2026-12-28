import { describe, expect, it } from 'vitest'
import { foldPreviews } from './appPreviews'

const apps = [
  { name: 'shop' },
  { name: 'shop-pr-7', preview_of: { app: 'shop', pr_number: 7 } },
]

describe('foldPreviews', () => {
  it('hides previews and counts them', () => {
    expect(foldPreviews(apps, false)).toEqual({
      visible: [apps[0]],
      previews: 1,
    })
  })
  it('keeps every row when previews are shown', () => {
    expect(foldPreviews(apps, true)).toEqual({ visible: apps, previews: 1 })
  })
})
