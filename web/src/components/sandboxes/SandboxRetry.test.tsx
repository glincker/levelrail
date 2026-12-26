import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CreateSandboxDialog } from './CreateSandboxDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('sandbox retry', () => {
  it('opens with the earlier ref filled in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]'))),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <CreateSandboxDialog initial={{ source: 'app:web', ref: 'feat/x' }} />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByDisplayValue('feat/x')).toBeTruthy()
  })
})
