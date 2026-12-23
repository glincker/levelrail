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
      ({ g }) => useInfraCanvas('p1', g, ref, { current: null }),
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

describe('useInfraCanvas live pan', () => {
  it('moves the layer without committing view until the pan ends', () => {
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
    const layer = document.createElement('div')
    const ref = { current: el }
    const lref = { current: layer }
    const g = make(4)
    const { result } = renderHook(() => useInfraCanvas('p2', g, ref, lref))
    const before = result.current.view
    act(() => result.current.beginPan())
    act(() => result.current.panBy(30, 5))
    act(() => result.current.panBy(10, 0))
    expect(result.current.view).toBe(before)
    act(() => result.current.endPan())
    expect(result.current.view.x).toBe(before.x + 40)
    expect(result.current.view.y).toBe(before.y + 5)
  })
})
