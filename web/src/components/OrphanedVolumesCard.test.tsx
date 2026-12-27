import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { OrphanedVolumesCard } from './OrphanedVolumesCard'

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <OrphanedVolumesCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('OrphanedVolumesCard', () => {
  it('offers Retry when the list fails to load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderCard()
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  })

  it('confirms the selected volumes by name before deleting', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(Response.json([{ name: 'old-data', size_bytes: 1024 }])),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderCard()
    fireEvent.click(await screen.findByRole('checkbox'))
    fireEvent.click(screen.getByRole('button', { name: /Clean up selected/ }))
    expect(await screen.findByText('Delete 1 volume?')).toBeTruthy()
    expect(
      screen.getByText('Whether a backup of these exists is not known here.'),
    ).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('filters volumes by name', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json([{ name: 'old-data' }, { name: 'cache' }]),
        ),
      ),
    )
    renderCard()
    fireEvent.change(await screen.findByRole('searchbox'), {
      target: { value: 'cach' },
    })
    expect(screen.getAllByRole('checkbox')).toHaveLength(1)
  })

  it('says when a size is not reported', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json([{ name: 'old-data' }]))),
    )
    renderCard()
    expect(await screen.findByText('Size not reported')).toBeTruthy()
  })
})
