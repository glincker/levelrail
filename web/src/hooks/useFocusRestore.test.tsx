import { describe, expect, it } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { useFocusRestore } from './useFocusRestore'

function Panel({ onClose }: { onClose: () => void }) {
  useFocusRestore(true, {
    inside: (el) => el.closest('[data-panel]') !== null,
  })
  return (
    <div data-panel="">
      <button onClick={onClose}>close</button>
    </div>
  )
}

function Host() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button onClick={() => setOpen(true)}>opener</button>
      <button>other</button>
      {open ? <Panel onClose={() => setOpen(false)} /> : null}
    </>
  )
}

describe('useFocusRestore', () => {
  it('refocuses the opener when the panel closes from inside', () => {
    render(<Host />)
    const opener = screen.getByText('opener')
    opener.focus()
    fireEvent.click(opener)
    act(() => screen.getByText('close').focus())
    fireEvent.pointerDown(screen.getByText('close'))
    fireEvent.click(screen.getByText('close'))
    expect(document.activeElement).toBe(opener)
  })

  it('leaves focus alone when the close came from a press elsewhere', () => {
    render(<Host />)
    const opener = screen.getByText('opener')
    opener.focus()
    fireEvent.click(opener)
    fireEvent.pointerDown(screen.getByText('other'))
    act(() => opener.blur())
    fireEvent.click(screen.getByText('close'))
    expect(document.activeElement).toBe(document.body)
  })
})
