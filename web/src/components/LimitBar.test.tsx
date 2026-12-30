import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppLimitBar } from './LimitBar'

const MIB = 1_048_576

function show(value: string, points: { timestamp: string; value: number }[]) {
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(
      new Response(
        JSON.stringify(url.includes('/metrics?') ? { points } : null),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <AppLimitBar appName="web" dimension="memory" value={value} />
      </AllI18n>
    </QueryClientProvider>,
  )
  return fetchMock
}

const history = [
  { timestamp: '2026-01-01T00:00:00Z', value: 900 * MIB },
  { timestamp: '2026-01-03T00:00:00Z', value: 100 * MIB },
]

afterEach(() => vi.unstubAllGlobals())

describe('AppLimitBar', () => {
  it('warns when the limit is under the 7 day peak', async () => {
    show('512', history)
    expect(await screen.findByText(/below the 7 day peak/)).toBeTruthy()
  })

  it('stays quiet for a limit above the peak', async () => {
    show('2048', history)
    expect(await screen.findByText(/Your limit/)).toBeTruthy()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('shows nothing without history', async () => {
    const fetchMock = show('512', [])
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByText(/7 days/)).toBeNull()
  })
})
