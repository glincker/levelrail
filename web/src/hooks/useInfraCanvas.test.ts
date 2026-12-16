import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { ProjectTopologyGraph } from '../types/projectTopology'
import { useInfraCanvas } from './useInfraCanvas'

const node = (id: string) => ({
  id,
  kind: 'app' as const,
  label: id,
})
const make = (n: number): ProjectTopologyGraph => ({
  nodes: Array.from({ length: n }, (_, i) => node(`app:a${i}`)),
  edges: [],
})

describe('useInfraCanvas auto-fit', () => {
  it('fits when nodes arrive late and stops once the user pans', () => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
      },
    )
    const el = document.createElement('div')
    Object.defineProperty(el, 'clientWidth', { value: 400 })
    Object.defineProperty(el, 'clientHeight', { value: 400 })
    const ref = { current: el }
    const { result, rerender } = renderHook(
      ({ g }) => useInfraCanvas('p1', g, ref),
      { initialProps: { g: make(0) } },
    )
    expect(result.current.view.scale).toBe(1)
    rerender({ g: make(4) })
    expect(result.current.view.scale).toBeLessThan(1)
    act(() => result.current.panBy(10, 0))
    const after = result.current.view
    rerender({ g: make(8) })
    expect(result.current.view).toEqual(after)
  })
})
