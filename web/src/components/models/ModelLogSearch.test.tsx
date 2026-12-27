import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { ModelLogSearch } from './ModelLogSearch'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ModelLogSearch', () => {
  it('sends the search text to the stored logs endpoint', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(new Response('{"entries":null}')),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ModelLogSearch modelName="chat" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByText('No log lines match in this time range.'),
    ).toBeTruthy()
    fireEvent.change(screen.getByRole('searchbox'), {
      target: { value: 'oom' },
    })
    await vi.waitFor(() => {
      expect(fetchMock.mock.calls.at(-1)?.[0]).toMatch(
        /\/api\/v1\/models\/chat\/logs\?.*q=oom/,
      )
    })
  })
})
