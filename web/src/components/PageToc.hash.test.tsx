import { cleanup, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PageToc } from './PageToc'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  window.location.hash = ''
})

describe('PageToc hash target', () => {
  it('does not throw on a hash that is not a valid escape', () => {
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        observe() {}
        disconnect() {}
      },
    )
    window.location.hash = '#50%'
    expect(() =>
      render(<PageToc items={[{ id: 'backups', label: 'Backups' }]} />),
    ).not.toThrow()
  })

  it('scrolls back to it when late content moves it, until the reader acts', async () => {
    let resize = () => {}
    let connected = false
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          resize = () => {
            if (connected) cb()
          }
        }
        observe() {
          connected = true
        }
        disconnect() {
          connected = false
        }
      },
    )
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        observe() {}
        disconnect() {}
      },
    )
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    window.location.hash = '#point-in-time'

    render(
      <div>
        <div id="point-in-time" />
        <PageToc items={[{ id: 'backups', label: 'Backups' }]} />
      </div>,
    )
    await vi.waitFor(() => {
      expect(scroll).toHaveBeenCalledTimes(1)
    })
    resize()
    expect(scroll).toHaveBeenCalledTimes(2)
    window.dispatchEvent(new Event('wheel'))
    resize()
    expect(scroll).toHaveBeenCalledTimes(2)
  })
})
