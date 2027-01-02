import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { DomainApiKeyList } from './DomainApiKeyList'

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

function renderList(respond: (method: string) => Response) {
  const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve(respond(init?.method ?? 'GET')),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <AllI18n>
        <DomainApiKeyList appName="web" domain="api.example.com" />
      </AllI18n>
    </QueryClientProvider>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DomainApiKeyList', () => {
  it('shows a field error and sends nothing for a bad number', async () => {
    const fetchMock = renderList(() => json([]))
    const user = userEvent.setup()
    expect(await screen.findByText('No keys yet.')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Name'), 'partner')
    await user.type(screen.getByLabelText('Requests per minute'), '1.5')
    await user.click(screen.getByRole('button', { name: 'Create key' }))
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Enter a positive whole number',
    )
    expect(
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST'),
    ).toHaveLength(0)
  })

  it('says so while a key usage is loading', async () => {
    let reads = 0
    renderList(() => {
      reads += 1
      // The list answers; the usage read after it never settles.
      return reads === 1
        ? json([{ id: 'k1', name: 'partner', status: 'active' }])
        : (new Promise(() => {}) as unknown as Response)
    })
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Usage' }))
    expect(document.querySelector('[data-slot="skeleton"]')).not.toBeNull()
  })

  it('offers a retry when the list fails to load', async () => {
    let calls = 0
    renderList(() => {
      calls += 1
      return calls === 1 ? json({ error: 'boom' }, 500) : json([])
    })
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /retry/i }))
    expect(await screen.findByText('No keys yet.')).toBeInTheDocument()
  })
})
