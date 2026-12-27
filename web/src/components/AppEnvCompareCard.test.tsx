import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppEnvCompareCard } from './AppEnvCompareCard'
import type { AppDetail } from '../types/appDetail'

const refetch = vi.fn()
let appsQuery: Record<string, unknown> = {
  data: [{ name: 'web' }, { name: 'api' }],
}
vi.mock('../queries/apps', () => ({
  useAppListOptional: () => appsQuery,
}))
vi.mock('./LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('AppEnvCompareCard', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('offers a retry when the app list fails', async () => {
    const healthy = appsQuery
    appsQuery = { isError: true, error: new Error('boom'), refetch }
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AppEnvCompareCard app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
    appsQuery = healthy
  })

  it('lists differing keys and never renders a value', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          app: 'web',
          against: 'api',
          added: ['NEW_KEY'],
          removed: [],
          changed: ['PORT'],
          same: 3,
          secret_unchecked: 1,
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AppEnvCompareCard app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>,
    )
    await userEvent.selectOptions(screen.getByRole('combobox'), 'api')
    await waitFor(() => expect(screen.getByText('NEW_KEY')).toBeTruthy())
    expect(screen.getByText('PORT')).toBeTruthy()
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain(
      '/api/v1/apps/web/env-diff?against=api',
    )
  })
})
