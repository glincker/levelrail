import { afterEach, describe, expect, it, vi } from 'vitest'
import { holdInView } from './holdInView'

describe('holdInView', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('re-aligns on layout change and stops on wheel', () => {
    let notify: () => void = () => undefined
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          notify = cb
        }
        observe() {}
        disconnect() {}
      },
    )
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    const el = document.createElement('div')
    const spy = vi.fn()
    el.scrollIntoView = spy
    const stop = holdInView(el)
    expect(spy).toHaveBeenCalledTimes(1)
    notify()
    expect(spy).toHaveBeenCalledTimes(2)
    window.dispatchEvent(new Event('wheel'))
    stop()
  })
})
