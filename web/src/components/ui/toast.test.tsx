import { act, render, renderHook, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Toaster, toast, toastUndo, UNDO_TOAST_MS, useUndoable } from './toast'

describe('toast announcements', () => {
  it('announces a new toast through a live region', async () => {
    render(<Toaster />)
    act(() => {
      toast.add({ title: 'Saved the thing', type: 'success' })
    })
    expect(await screen.findByText('Saved the thing')).toBeInTheDocument()
    const live = document.querySelector('[aria-live]')
    expect(live).not.toBeNull()
  })
})

describe('toastUndo', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('undo cancels the commit', () => {
    const onCommit = vi.fn()
    const onUndo = vi.fn()
    const h = toastUndo({ title: 't', undoLabel: 'Undo', onCommit, onUndo })
    h.undo()
    vi.advanceTimersByTime(UNDO_TOAST_MS + 1)
    expect(onCommit).not.toHaveBeenCalled()
    expect(onUndo).toHaveBeenCalledTimes(1)
  })

  it('commits once when the window expires', () => {
    const onCommit = vi.fn()
    toastUndo({ title: 't', undoLabel: 'Undo', onCommit })
    vi.advanceTimersByTime(UNDO_TOAST_MS - 1)
    expect(onCommit).not.toHaveBeenCalled()
    vi.advanceTimersByTime(2)
    expect(onCommit).toHaveBeenCalledTimes(1)
  })

  it('commits pending actions when the owner unmounts', () => {
    const onCommit = vi.fn()
    const { result, unmount } = renderHook(() => useUndoable())
    result.current({ title: 't', undoLabel: 'Undo', onCommit })
    unmount()
    expect(onCommit).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(UNDO_TOAST_MS + 1)
    expect(onCommit).toHaveBeenCalledTimes(1)
  })
})
