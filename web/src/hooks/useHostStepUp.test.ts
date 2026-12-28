import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { EnvApiError } from '../queries/envProtection'
import { useHostStepUp } from './useHostStepUp'

const needed = new EnvApiError(403, 'confirm it is you', 'step_up_required')

describe('useHostStepUp', () => {
  it('runs the change again once the owner is verified', async () => {
    const change = vi
      .fn<() => Promise<string>>()
      .mockRejectedValueOnce(needed)
      .mockResolvedValueOnce('done')
    const { result } = renderHook(() => useHostStepUp())
    let run: Promise<string> = Promise.resolve('')
    act(() => {
      run = result.current.run(change)
    })
    await waitFor(() => expect(result.current.waiting).not.toBeNull())
    await act(async () => {
      result.current.waiting?.verified()
      await run
    })
    await expect(run).resolves.toBe('done')
    expect(change).toHaveBeenCalledTimes(2)
    expect(result.current.waiting).toBeNull()
  })

  it('does not run it again when the prompt is cancelled', async () => {
    const change = vi.fn<() => Promise<string>>().mockRejectedValue(needed)
    const { result } = renderHook(() => useHostStepUp())
    let run: Promise<unknown> = Promise.resolve()
    act(() => {
      run = result.current.run(change).catch((e: unknown) => e)
    })
    await waitFor(() => expect(result.current.waiting).not.toBeNull())
    await act(async () => {
      result.current.waiting?.cancel()
      await run
    })
    expect(await run).toBe(needed)
    expect(change).toHaveBeenCalledTimes(1)
  })
})
