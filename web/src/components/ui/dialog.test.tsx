import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from './dialog'

describe('DialogContent material', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('opens with the glass material when reduced motion is requested', () => {
    vi.stubGlobal(
      'matchMedia',
      (query: string) =>
        ({
          matches: query.includes('prefers-reduced-motion'),
          media: query,
          addEventListener: vi.fn(),
          removeEventListener: vi.fn(),
        }) as unknown as MediaQueryList,
    )
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>Rename</DialogTitle>
        </DialogContent>
      </Dialog>,
    )
    expect(screen.getByRole('dialog')).toHaveClass(
      'menu-surface',
      'motion-overlay',
    )
    expect(screen.getByText('Rename')).toBeInTheDocument()
  })

  it('scrolls vertically only so wide content never adds a horizontal scrollbar', () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogTitle>Wide</DialogTitle>
        </DialogContent>
      </Dialog>,
    )
    const dialog = screen.getByRole('dialog')
    const body = dialog.querySelector('[data-slot="dialog-body"]')
    expect(body).toHaveClass('overflow-x-hidden', 'overflow-y-auto')
    expect(dialog).toHaveClass('overflow-hidden!')
  })
})

describe('DialogContent close control', () => {
  it('pins the plate to the end corner and reserves header space so it never overlaps the title', () => {
    render(
      <Dialog open>
        <DialogContent className="flex flex-col overflow-hidden">
          <DialogHeader>
            <DialogTitle>Create a database</DialogTitle>
          </DialogHeader>
        </DialogContent>
      </Dialog>,
    )
    const plate = document.querySelector('[data-slot="dialog-controls"]')
    expect(plate).toHaveClass('absolute', 'end-0', 'top-0')
    expect(screen.getByRole('dialog')).toContainElement(plate as HTMLElement)
    const header = document.querySelector('[data-slot="dialog-header"]')
    expect(header).toHaveClass('pe-14')
    expect(header).not.toHaveClass('-mx-(--glinr-dialog-pad)')
    expect(header?.closest('[data-slot="dialog-body"]')).toBeNull()
  })
})
