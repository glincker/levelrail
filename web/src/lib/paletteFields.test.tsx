import { describe, expect, it, vi } from 'vitest'
import de from '../locales/de/palette.json'
import en from '../locales/en/palette.json'
import es from '../locales/es/palette.json'
import fr from '../locales/fr/palette.json'
import ja from '../locales/ja/palette.json'
import ptBR from '../locales/pt-BR/palette.json'
import ru from '../locales/ru/palette.json'
import zhCN from '../locales/zh-CN/palette.json'
import { PALETTE_FIELDS, scrollIfHashed, visibleFields } from './paletteFields'

const LOCALES = { de, en, es, fr, ja, 'pt-BR': ptBR, ru, 'zh-CN': zhCN }

describe('palette fields', () => {
  it('has unique ids', () => {
    const ids = PALETTE_FIELDS.map((f) => f.id)
    expect(new Set(ids).size).toBe(ids.length)
  })

  it.each(Object.entries(LOCALES))('has text in %s', (_, table) => {
    const fields: Record<string, unknown> = table.fields
    const areas: Record<string, string> = table.fields.areas
    for (const f of PALETTE_FIELDS) {
      expect(fields[f.id], f.id).toBeDefined()
      expect(areas[f.area], f.area).toBeTruthy()
    }
  })

  it('hides root only cards without the ability', () => {
    const hidden = visibleFields(() => false).map((f) => f.id)
    expect(hidden).not.toContain('disk-autopilot')
    expect(hidden).not.toContain('stale-secrets')
    expect(hidden).toContain('dns-lookups')
    expect(visibleFields(() => true)).toHaveLength(PALETTE_FIELDS.length)
  })

  it('scrolls only to the card named by the hash', () => {
    const el = document.createElement('div')
    el.id = 'dns-lookups'
    const scroll = vi.fn()
    el.scrollIntoView = scroll
    window.location.hash = '#other'
    scrollIfHashed(el)
    expect(scroll).not.toHaveBeenCalled()
    window.location.hash = '#dns-lookups'
    scrollIfHashed(el)
    expect(scroll).toHaveBeenCalledTimes(1)
    window.location.hash = ''
  })
})
