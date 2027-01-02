import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FormsInboxPage } from './FormsInboxPage'
import { AllI18n } from '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const submission = (id: number, message: string, day: string) => ({
  id,
  app: 'site',
  form: 'contact',
  fields: { message },
  spam: false,
  created_at: `2026-01-${day}T00:00:00Z`,
})

function answer(url: string): Response {
  if (url.endsWith('/api/v1/apps')) return json([{ name: 'site' }])
  return json({
    submissions: [submission(2, 'newer', '02'), submission(1, 'older', '01')],
    denied: false,
  })
}

describe('FormsInboxPage', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists every app newest first from one request', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => Promise.resolve(answer(url))),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <FormsInboxPage />
      </QueryClientProvider>,
      { wrapper: AllI18n },
    )
    await screen.findByText('newer')
    expect(screen.getAllByRole('definition').map((e) => e.textContent)).toEqual(
      ['newer', 'older'],
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('says entries are not readable instead of claiming there are none', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.includes('/apps-form-submissions')
            ? json({ submissions: [], denied: true })
            : answer(url),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <FormsInboxPage />
      </QueryClientProvider>,
      { wrapper: AllI18n },
    )
    await screen.findByText('No permission to read entries')
    expect(screen.queryByText('No submissions yet')).not.toBeInTheDocument()
  })
})
