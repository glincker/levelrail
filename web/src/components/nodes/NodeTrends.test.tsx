import { act, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { NodeTrends } from './NodeTrends'

let report: (visible: boolean) => void = () => {}

class FakeObserver {
  constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
    report = (isIntersecting) => callback([{ isIntersecting }])
  }
  observe() {}
  disconnect() {}
}

afterEach(() => vi.unstubAllGlobals())

describe('NodeTrends', () => {
  it('requests metrics only once the row is on screen', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ points: [] }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('IntersectionObserver', FakeObserver)
    renderWithQueryI18n(<NodeTrends nodeId="n1" />)
    act(() => report(false))
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(fetchMock).not.toHaveBeenCalled()

    act(() => report(true))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3))
  })
})
