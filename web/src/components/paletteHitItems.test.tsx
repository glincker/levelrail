import { isValidElement } from 'react'
import {
  ActivityGlassIcon,
  BellGlassIcon,
  CountdownGlassIcon,
  LayoutTemplateGlassIcon,
  SirenGlassIcon,
  WorkflowGlassIcon,
} from '@thesvg/ui-react'
import { describe, expect, it } from 'vitest'
import palette from '../locales/en/palette.json'
import { kindIcon } from './paletteHitItems'

describe('search kind mapping', () => {
  it.each([
    ['static-site', LayoutTemplateGlassIcon],
    ['scheduled-task', CountdownGlassIcon],
    ['pipeline', WorkflowGlassIcon],
    ['monitor', ActivityGlassIcon],
    ['alert-rule', BellGlassIcon],
    ['incident', SirenGlassIcon],
  ] as const)('gives %s its own icon and label', (kind, icon) => {
    const node = kindIcon(kind)
    expect(isValidElement(node) && node.type).toBe(icon)
    expect(palette.kind[kind]).toBeTruthy()
  })
})
