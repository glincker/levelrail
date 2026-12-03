import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { LocalBackupStatusStrip } from './LocalBackupStatusStrip'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderStrip() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <LocalBackupStatusStrip />
    </QueryClientProvider>,
  )
}

describe('LocalBackupStatusStrip', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the low disk skip, retention and floor', async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          last_skip_at: '2026-09-24T03:00:00Z',
          last_skip: 'only 100 MB free, need 512 MB',
          keep: 5,
          min_free_mb: 512,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    renderStrip()
    expect(
      await screen.findByText('only 100 MB free, need 512 MB'),
    ).toBeTruthy()
    expect(screen.getByText('localBackupStatus.keepValue')).toBeTruthy()
    expect(screen.getByText('localBackupStatus.floorValue')).toBeTruthy()
  })

  it('hides when the call fails', async () => {
    fetchMock.mockResolvedValue(new Response('{}', { status: 403 }))
    const { container } = renderStrip()
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container.textContent).toBe('')
  })
})
