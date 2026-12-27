import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { SiteChecksCard } from './SiteChecksCard'

vi.mock('../../queries/pagesSites', () => ({
  siteChecksKey: () => ['checks'],
  siteChecksQueryOptions: () => ({
    queryKey: ['checks'],
    queryFn: () => ({
      score: 100,
      files_scanned: 1,
      total_bytes: 1,
      truncated: false,
      checks: [{ id: 'a', status: 'ok', title: 'Index file' }],
    }),
  }),
}))

describe('SiteChecksCard', () => {
  it('reveals passing checks from a labelled button', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SiteChecksCard name="site" />
      </QueryClientProvider>,
    )
    const button = await screen.findByRole('button', { name: /passing/i })
    expect(screen.queryByText('Index file')).toBeNull()
    fireEvent.click(button)
    expect(screen.getByText('Index file')).toBeTruthy()
  })
})
