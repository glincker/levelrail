import { describe, expect, it } from 'vitest'
import { gpuFromForm, gpuMode } from './gpuRequest'

describe('gpu request', () => {
  it('round trips off, all, a count and pinned devices', () => {
    expect(gpuFromForm(gpuMode(undefined), '')).toBeUndefined()
    expect(gpuFromForm(gpuMode({ count: -1 }), '')).toEqual({ count: -1 })
    expect(gpuFromForm(gpuMode({ count: 2 }), '2')).toEqual({ count: 2 })
    const pinned = { device_ids: ['0'] }
    expect(gpuFromForm(gpuMode(pinned), '', pinned)).toBe(pinned)
  })
})
