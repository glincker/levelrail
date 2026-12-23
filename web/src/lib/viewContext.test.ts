import { describe, expect, it } from 'vitest'
import {
  canvasSelection,
  contextFromPath,
  dashboardPathFor,
  normalizeViewContext,
  parseNode,
} from './viewContext'

describe('viewContext', () => {
  it('parses nodes and drops unknown shapes', () => {
    expect(parseNode('app:web')).toEqual({ kind: 'app', name: 'web' })
    expect(parseNode('database:pg')).toEqual({ kind: 'database', name: 'pg' })
    expect(parseNode('group:g1')).toEqual({ kind: 'group', name: 'g1' })
    expect(parseNode('group:')).toBeUndefined()
    expect(parseNode('volume:x')).toBeUndefined()
    expect(parseNode(7)).toBeUndefined()
  })

  it('keeps a known tab and drops unknown or orphan tabs', () => {
    expect(normalizeViewContext({ node: 'app:web', tab: 'logs' })).toEqual({
      node: 'app:web',
      tab: 'logs',
    })
    expect(normalizeViewContext({ node: 'app:web', tab: 'nope' })).toEqual({
      node: 'app:web',
    })
    expect(normalizeViewContext({ tab: 'logs' })).toEqual({})
  })

  it('maps to the dashboard route and back', () => {
    const ctx = { node: 'app:my app', tab: 'environment' }
    const path = dashboardPathFor(ctx)
    expect(path).toBe('/apps/my%20app/environment')
    expect(contextFromPath(path ?? '')).toEqual(ctx)
    expect(dashboardPathFor({ node: 'database:pg' })).toBe('/databases/pg')
    expect(contextFromPath('/projects/p1')).toEqual({})
  })

  it('builds a canvas selection', () => {
    expect(canvasSelection({ node: 'database:pg', tab: 'logs' })).toEqual({
      nodeId: 'database:pg',
      tab: 'logs',
    })
    expect(canvasSelection({ node: 'bogus' })).toBeUndefined()
  })
})
