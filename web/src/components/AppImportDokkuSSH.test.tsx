import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { AppImportConnect } from './AppImportConnect'
import { createTestQueryClient } from '@/test/testQueryClient'

afterEach(() => vi.unstubAllGlobals())

describe('Dokku over SSH', () => {
  it('offers the app name and hides the Docker socket field', async () => {
    const user = userEvent.setup()
    const calls: { url: string; body: unknown }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push({
          url,
          body: typeof init?.body === 'string' ? JSON.parse(init.body) : null,
        })
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve({ id: 's1' }),
        } as Response)
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <AppImportConnect onCreated={vi.fn()} />
        </QueryClientProvider>
      </AllI18n>,
    )
    await user.click(screen.getByRole('button', { name: 'Dokku over SSH' }))
    expect(screen.getByLabelText('App name')).toBeTruthy()
    expect(screen.queryByLabelText('Docker socket')).toBeNull()
  })
})
