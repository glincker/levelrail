import { describe, expect, it, vi, afterEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '@/test/allI18n'
import CleanStopCard from './CleanStopCard'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

function show(response: Response) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <AllI18n>
        <CleanStopCard appName="web" />
      </AllI18n>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('CleanStopCard', () => {
  it('shows the plan with the old value for a forced stop', async () => {
    show(
      Response.json({
        app: 'web',
        state: 'forced',
        stops: 8,
        forced: 8,
        reason: 'no_handler',
        fix: { field: 'init', from: 'false', to: 'true' },
        revision: 'r1',
      }),
    )
    expect(await screen.findByText(/8 of its last 8 stops/)).toBeTruthy()
    expect(screen.getByRole('button')).toBeTruthy()
  })

  it('shows a load error as an error, never as clean', async () => {
    show(Response.json({ error: 'boom' }, { status: 500 }))
    expect((await screen.findByRole('alert')).textContent).toContain('boom')
    expect(screen.queryByText(/last stop was clean/i)).toBeNull()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})
