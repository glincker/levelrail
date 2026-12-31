import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { rememberChoice, useDefaultChoice } from './useDefaultChoice'

const two = [{ id: 'a' }, { id: 'b' }]

beforeEach(() => {
  window.localStorage.clear()
})

describe('useDefaultChoice', () => {
  it('picks the only option', () => {
    const set = vi.fn()
    renderHook(() => useDefaultChoice('f', [{ id: 'a' }], '', set))
    expect(set).toHaveBeenCalledWith('a')
  })

  it('picks the last used of several, and nothing without one', () => {
    const set = vi.fn()
    renderHook(() => useDefaultChoice('f', two, '', set))
    expect(set).not.toHaveBeenCalled()
    rememberChoice('f', 'b')
    renderHook(() => useDefaultChoice('f', two, '', set))
    expect(set).toHaveBeenCalledWith('b')
  })

  it('never replaces a choice', () => {
    const set = vi.fn()
    renderHook(() => useDefaultChoice('f', [{ id: 'a' }], 'z', set))
    expect(set).not.toHaveBeenCalled()
  })
})
