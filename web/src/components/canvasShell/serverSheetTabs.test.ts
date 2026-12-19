import { describe, expect, it } from 'vitest'
import { opensSheet } from '../../lib/canvasFocus'
import { parseNode } from '../../lib/viewContext'
import { parseSheetTab, sheetTabsFor } from './resourceSheetTabs'

describe('server sheet', () => {
  it('maps a server node to overview, apps and settings', () => {
    const node = parseNode('server:edge-1')
    expect(node).toEqual({ kind: 'server', name: 'edge-1' })
    expect(sheetTabsFor(node!)).toEqual(['overview', 'apps', 'settings'])
    expect(parseSheetTab(node!, 'nope')).toBe('overview')
  })

  it('opens a sheet for topology server nodes', () => {
    expect(opensSheet({ id: 'node:n1', kind: 'node', label: 'edge-1' })).toBe(
      true,
    )
  })
})
