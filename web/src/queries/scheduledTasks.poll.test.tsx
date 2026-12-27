import { renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useScheduledTasks } from './scheduledTasks'
import { pollMs } from '../lib/pollTier'
import { createTestQueryClient } from '@/test/testQueryClient'

const RUNNING_POLL_MS = 2000

function stubList(tasks: unknown[]) {
  const fetchMock = vi.fn(() =>
    Promise.resolve({
      ok: true,
      status: 200,
      json: () => Promise.resolve(tasks),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderList() {
  const client = createTestQueryClient()
  return renderHook(() => useScheduledTasks('demo-app'), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

describe('useScheduledTasks polling', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('polls a settled list on the steady tier', async () => {
    vi.useFakeTimers()
    const fetchMock = stubList([{ id: 'sct_1' }])
    renderList()
    await vi.advanceTimersByTimeAsync(RUNNING_POLL_MS + 100)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(pollMs('steady'))
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('polls faster while a job runs', async () => {
    vi.useFakeTimers()
    const fetchMock = stubList([
      { id: 'sct_1', running_since: '2026-08-15T03:00:00Z' },
    ])
    renderList()
    await vi.advanceTimersByTimeAsync(RUNNING_POLL_MS + 100)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
