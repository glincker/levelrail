import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../test/allI18n'
import { SetPrimaryDomainPrompt } from './SetPrimaryDomainPrompt'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a>{children}</a>,
}))

describe('SetPrimaryDomainPrompt', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends one save when Enter is pressed again while saving', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      init?.method === 'PUT'
        ? new Promise<Response>(() => {})
        : Promise.resolve(new Response('{}', { status: 200 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <SetPrimaryDomainPrompt />
        </QueryClientProvider>
      </AllI18n>,
    )
    const input = await screen.findByRole('textbox')
    fireEvent.change(input, { target: { value: 'ops.example.com' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await screen.findByRole('button', { name: /Saving/ })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.filter((c) => c[1]?.method === 'PUT'),
      ).toHaveLength(1)
    })
  })
})
