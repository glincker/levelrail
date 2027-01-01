import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { PostDeployWatchCard } from './PostDeployWatchCard'

function failingFetch() {
  return vi.fn(() =>
    Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PostDeployWatchCard', () => {
  it('offers a retry when the settings fail to load', async () => {
    vi.stubGlobal('fetch', failingFetch())
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <PostDeployWatchCard appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      await screen.findByRole('button', { name: 'Retry' }, { timeout: 5000 }),
    ).toBeInTheDocument()
  })
})
