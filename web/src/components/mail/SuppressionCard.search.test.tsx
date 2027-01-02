import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../../test/allI18n'
import { SuppressionCard } from './SuppressionCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SuppressionCard search', () => {
  it('finds an address past the first page', async () => {
    const list = Array.from({ length: 60 }, (_, i) => ({
      email: `user${i}@example.com`,
      reason: 'unsubscribed',
    }))
    vi.stubGlobal('fetch', () =>
      Promise.resolve(Response.json({ suppressions: list })),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <SuppressionCard />
        </AllI18n>
      </QueryClientProvider>,
    )
    const search = await screen.findByRole('searchbox')
    expect(screen.queryByText('user55@example.com')).toBeNull()
    fireEvent.change(search, { target: { value: 'user55' } })
    expect(screen.getByText('user55@example.com')).toBeInTheDocument()
  })
})
