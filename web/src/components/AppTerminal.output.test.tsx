import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { AppTerminal } from './AppTerminal'

const copy = vi.hoisted(() => vi.fn(() => Promise.resolve(true)))
vi.mock('@/lib/clipboard', () => ({ copyText: copy }))
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    rows = 24
    cols = 80
    options = {}
    buffer = {
      active: {
        length: 3,
        getLine: (i: number) => ({
          isWrapped: i === 1,
          translateToString: () => ['ls -', 'la', ''][i],
        }),
      },
    }
    loadAddon = vi.fn()
    open = vi.fn()
    focus = vi.fn()
    write = vi.fn()
    dispose = vi.fn()
    onData = () => ({ dispose: vi.fn() })
    onBinary = () => ({ dispose: vi.fn() })
    onResize = () => ({ dispose: vi.fn() })
  },
}))
vi.mock('@xterm/addon-fit', () => ({
  FitAddon: class {
    fit = vi.fn()
  },
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('copies the scrollback and toggles a taller panel', () => {
  vi.stubGlobal(
    'WebSocket',
    class {
      close = vi.fn()
    },
  )
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe = vi.fn()
      disconnect = vi.fn()
    },
  )
  render(<AppTerminal name="web" debugCopyId="dbg1" />, { wrapper: AllI18n })

  fireEvent.click(screen.getByRole('button', { name: 'Copy output' }))
  expect(copy).toHaveBeenCalledWith('ls -la')

  const createObjectURL = vi.fn(() => 'blob:x')
  vi.stubGlobal(
    'URL',
    Object.assign(URL, { createObjectURL, revokeObjectURL: vi.fn() }),
  )
  fireEvent.click(screen.getByRole('button', { name: 'Download output' }))
  expect(createObjectURL).toHaveBeenCalled()

  fireEvent.click(screen.getByRole('button', { name: 'Expand' }))
  expect(screen.getByRole('button', { name: 'Shrink' })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
})
