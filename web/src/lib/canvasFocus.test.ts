import { describe, expect, it } from 'vitest'
import {
  clickStep,
  escapeStep,
  FOCUS_IDLE,
  reopensPopover,
} from './canvasFocus'

const view = { x: 5, y: 6, scale: 0.8 }

describe('canvasFocus', () => {
  it('first click focuses and remembers the camera', () => {
    const r = clickStep(FOCUS_IDLE, 'app:a', true, view)
    expect(r.effect).toBe('focus')
    expect(r.state).toEqual({ id: 'app:a', restore: view })
  })

  it('second click opens the sheet for apps, nothing for other kinds', () => {
    const s = { id: 'app:a', restore: view }
    expect(clickStep(s, 'app:a', true, view).effect).toBe('open')
    expect(clickStep(s, 'domain:d', false, view).effect).toBe('focus')
    const d = { id: 'domain:d', restore: view }
    expect(clickStep(d, 'domain:d', false, view).effect).toBe('none')
  })

  it('moving focus keeps the first camera to return to', () => {
    const s = { id: 'app:a', restore: view }
    const next = { x: 0, y: 0, scale: 1.2 }
    expect(clickStep(s, 'app:b', true, next).state.restore).toBe(view)
  })

  it('Esc leaves a sheet to its own handler, then restores the camera', () => {
    const s = { id: 'app:a', restore: view }
    expect(escapeStep(s, true)).toEqual({ state: s, effect: 'none' })
    expect(escapeStep(s, false)).toEqual({
      state: FOCUS_IDLE,
      effect: 'restore',
    })
    expect(escapeStep(FOCUS_IDLE, false).effect).toBe('none')
    expect(escapeStep({ id: 'x', restore: null }, false).effect).toBe(
      'deselect',
    )
  })

  it('a repeat click on a focused card without a sheet reopens its popover', () => {
    const focused = { id: 'domain:a', restore: view }
    expect(reopensPopover(focused, 'domain:a', false)).toBe(true)
    expect(reopensPopover(focused, 'domain:a', true)).toBe(false)
    expect(reopensPopover(focused, 'domain:b', false)).toBe(false)
    expect(reopensPopover(FOCUS_IDLE, 'domain:a', false)).toBe(false)
  })
})
