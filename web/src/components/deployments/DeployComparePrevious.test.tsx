import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { ComparePreviousLink } from './ComparePreviousLink'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      search,
      ...rest
    }: {
      children?: ReactNode
      search?: { from: string; to: string }
    }) => (
      <a
        href={`/compare?from=${search?.from}&to=${search?.to}`}
        className={'className' in rest ? String(rest.className) : undefined}
      >
        {children}
      </a>
    ),
  }
})

const attempt = (id: string, day: string, status = 'succeeded') => ({
  id,
  status,
  image: `web:${id}`,
  started_at: `2026-01-${day}T00:00:00Z`,
})

function mount(deployId: string) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(
        JSON.stringify([
          attempt('c', '03'),
          attempt('b', '02', 'failed'),
          attempt('a', '01'),
        ]),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <ComparePreviousLink appName="web" deployId={deployId} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ComparePreviousLink', () => {
  it('compares with the successful release before, skipping failures', async () => {
    mount('c')
    const link = await screen.findByText('Compare with previous')
    expect(link.closest('a')).toHaveAttribute('href', '/compare?from=a&to=c')
  })

  it('renders nothing for the first release', async () => {
    const fetchMock = mount('a')
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByText('Compare with previous')).not.toBeInTheDocument()
  })
})
