import { cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useRunLiveFeedback, type RunLiveState } from './useRunLiveFeedback'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

const labels = {
  running: 'Building:',
  failed: 'Failed:',
  doneToast: 'Done',
  failedToast: 'The run failed.',
  subject: 'web',
}

describe('useRunLiveFeedback notification', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it.each([
    [true, 1],
    [false, 0],
  ])('with a hidden tab %s sends %i', (hidden, calls) => {
    const ctor = vi.fn()
    vi.stubGlobal(
      'Notification',
      Object.assign(ctor, { permission: 'granted' }),
    )
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
    const { rerender } = renderHook(
      (state: RunLiveState) => useRunLiveFeedback(state, labels),
      { initialProps: 'running' },
    )
    rerender('failed')
    expect(ctor).toHaveBeenCalledTimes(calls)
  })
})
