import '../test/allI18n'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TopResourceConsumers } from './TopResourceConsumers'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve({
      ok: false,
      status,
      json: () => Promise.resolve({ error: 'boom' }),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderPanel() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <TopResourceConsumers apps={[]} />
    </QueryClientProvider>,
  )
}

describe('TopResourceConsumers', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says it failed to load and retries', async () => {
    const fetchMock = stubStatus(500)
    renderPanel()

    await screen.findByText('Top resource consumers')
    const before = fetchMock.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })

  it('marks the chosen ranking as pressed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json([{ name: 'main', kind: 'database', cpu_percent: 12 }]),
        ),
      ),
    )
    await renderInRouter(<TopResourceConsumers apps={[]} />)

    await screen.findByText('Top resource consumers')
    const group = screen.getByRole('group', { name: 'Top resource consumers' })
    expect(group.querySelectorAll('[aria-pressed="true"]')).toHaveLength(1)
  })

  it('renders nothing while telemetry is not configured (501)', async () => {
    const fetchMock = stubStatus(501)
    const { container } = renderPanel()

    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await waitFor(() => expect(container).toBeEmptyDOMElement())
  })

  it('asks for databases and labels their rows', async () => {
    const fetchMock = vi.fn((input: string) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            input.includes('include=databases')
              ? [{ name: 'main', kind: 'database', cpu_percent: 12 }]
              : [],
          ),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(<TopResourceConsumers apps={[]} />)

    await screen.findByText('Database')
    expect(screen.getByRole('link', { name: 'main' })).toHaveAttribute(
      'href',
      '/databases/main',
    )
  })
})
