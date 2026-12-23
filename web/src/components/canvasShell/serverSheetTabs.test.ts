import { describe, expect, it } from 'vitest'
import {
  canvasSelection,
  dashboardPathFor,
  parseNode,
} from '../../lib/viewContext'
import { parseSheetTab, sheetTabsFor } from './resourceSheetTabs'

describe('server sheet', () => {
  it('maps a server node to overview, apps and settings', () => {
    const node = parseNode('server:edge-1')
    expect(node).toEqual({ kind: 'server', name: 'edge-1' })
    expect(sheetTabsFor(node!)).toEqual(['overview', 'apps', 'settings'])
    expect(parseSheetTab(node!, 'nope')).toBe('overview')
  })

  it('links a server to its node page and selects its topology card', () => {
    expect(dashboardPathFor({ node: 'server:n1' })).toBe('/nodes/n1')
    expect(canvasSelection({ node: 'server:n1' })?.nodeId).toBe('node:n1')
  })
})
