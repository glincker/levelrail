import { describe, expect, it, vi } from 'vitest'
import {
  buildItemContextItems,
  type ItemContextInput,
} from './useItemContextPaletteItems'

const base = (over: Partial<ItemContextInput> = {}): ItemContextInput => ({
  labels: {
    pin: 'Pin app',
    unpin: 'Unpin app',
    open: 'Open app',
    copy: 'Copy app URL',
    connect: 'Connect an app',
    verify: 'Verify again',
    verifyKeywords: 'Verification',
  },
  togglePin: vi.fn(),
  openUrl: vi.fn(),
  copyUrl: vi.fn(),
  connect: vi.fn(),
  verify: vi.fn(),
  ...over,
})

const app = {
  name: 'web',
  pinned: false,
  url: 'https://web.example.com',
  offerCopy: true,
}

describe('buildItemContextItems', () => {
  it('offers nothing without an item in view', () => {
    expect(buildItemContextItems(base())).toEqual([])
  })

  it('pins, opens and copies the app in view', () => {
    const input = base({ app })
    const items = buildItemContextItems(input)
    expect(items.map((i) => i.label)).toEqual([
      'Pin app',
      'Open app',
      'Copy app URL',
    ])
    items.forEach((i) => i.run())
    expect(input.togglePin).toHaveBeenCalledWith('web')
    expect(input.openUrl).toHaveBeenCalledWith(app.url)
    expect(input.copyUrl).toHaveBeenCalledWith(app.url)
  })

  it('offers unpin only when the app has no URL', () => {
    const items = buildItemContextItems(
      base({ app: { ...app, pinned: true, url: null } }),
    )
    expect(items.map((i) => i.label)).toEqual(['Unpin app'])
  })

  it('gates the database actions', () => {
    expect(
      buildItemContextItems(
        base({
          database: { name: 'pg', canConnect: false, canVerify: false },
        }),
      ),
    ).toEqual([])
    const input = base({
      database: { name: 'pg', canConnect: true, canVerify: true },
    })
    const items = buildItemContextItems(input)
    items.forEach((i) => i.run())
    expect(input.connect).toHaveBeenCalledWith('pg')
    expect(input.verify).toHaveBeenCalled()
  })
})
