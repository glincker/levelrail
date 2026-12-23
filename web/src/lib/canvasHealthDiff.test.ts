import { describe, expect, it } from 'vitest'
import { healthChange } from './canvasHealthDiff'

const m = (o: Record<string, string>) => new Map(Object.entries(o))

describe('healthChange', () => {
  const labels = m({ a: 'api', b: 'db', c: 'web' })
  it('reports newly failed and recovered nodes by name', () => {
    const c = healthChange(
      m({ a: 'healthy', b: 'failed', c: 'healthy' }),
      m({ a: 'failed', b: 'healthy', c: 'healthy' }),
      labels,
    )
    expect(c).toEqual({ failed: ['api'], recovered: ['db'] })
  })
  it('ignores new nodes and unchanged health', () => {
    const c = healthChange(
      m({ a: 'failed' }),
      m({ a: 'failed', b: 'failed' }),
      labels,
    )
    expect(c).toEqual({ failed: [], recovered: [] })
  })
})
