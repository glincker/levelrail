import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { AppDetail } from '../../../types/appDetail'
import { AppBackingServices } from './AppBackingServices'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('../../QuickDatabaseButton', () => ({
  QuickDatabaseButton: () => <button type="button">create database</button>,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppBackingServices', () => {
  it('offers retry, not create, when connections fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'store down' }), {
            status: 500,
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AppBackingServices app={{ name: 'web' } as AppDetail} />
      </QueryClientProvider>,
      { wrapper: AllI18n },
    )
    expect(await screen.findByText(/store down/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'create database' }),
    ).not.toBeInTheDocument()
  })
})
