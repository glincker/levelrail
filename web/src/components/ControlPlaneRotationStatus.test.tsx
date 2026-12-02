import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ControlPlaneRotationStatus } from './ControlPlaneRotationStatus'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderIt() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <ControlPlaneRotationStatus />
    </QueryClientProvider>,
  )
}

describe('ControlPlaneRotationStatus', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('warns in plain words when free space is under the floor', async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          retain: 5,
          schedule_off: false,
          kept_count: 5,
          prune_pending: 2,
          free_mb: 100,
          min_free_mb: 512,
          next_run_at: '2026-12-03T03:00:00Z',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    renderIt()
    expect(await screen.findByText('cpBackupStatus.freeLow')).toBeTruthy()
    expect(screen.getByText('cpBackupStatus.prunePending')).toBeTruthy()
    expect(screen.getByText('5 / 5')).toBeTruthy()
  })
})
