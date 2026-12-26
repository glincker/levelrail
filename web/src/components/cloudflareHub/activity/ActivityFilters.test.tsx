import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SavedFilters } from './ActivityFilters'
import type { ActivityView } from './activityModel'

afterEach(() => vi.unstubAllGlobals())

describe('SavedFilters', () => {
  it('shows a failed load with a retry, not nothing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <SavedFilters
          view={{} as ActivityView}
          savedMax={0}
          onApply={() => undefined}
        />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
  })
})
