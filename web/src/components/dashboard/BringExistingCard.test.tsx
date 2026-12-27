import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { BringExistingCard } from './BringExistingCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children?: ReactNode
    to: string
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a {...rest} href={to}>
      {children}
    </a>
  ),
}))

describe('BringExistingCard', () => {
  afterEach(() => {
    window.localStorage.clear()
    vi.unstubAllGlobals()
  })

  it('offers once without scanning, and stays dismissed', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(new Response('[]')),
    )
    vi.stubGlobal('fetch', fetchMock)
    const ui = (
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <BringExistingCard />
        </QueryClientProvider>
      </AllI18n>
    )
    const first = render(ui)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Not now' }),
    )
    expect(first.container).toBeEmptyDOMElement()
    first.unmount()
    expect(render(ui).container).toBeEmptyDOMElement()
    expect(fetchMock.mock.calls.some(([url]) => url.includes('adopt'))).toBe(
      false,
    )
  })

  it('opens the review in a modal from the main button', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            url.includes('adopt')
              ? JSON.stringify({ candidates: [], managed_excluded: 0 })
              : '[]',
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <BringExistingCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Review what runs here' }),
    )
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(
      await screen.findByText('No unmanaged containers'),
    ).toBeInTheDocument()
  })
})
