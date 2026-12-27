import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CreateSandboxDialog } from './CreateSandboxDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

const APPS = JSON.stringify([{ name: 'web' }])

describe('sandbox env overrides', () => {
  it('names the bad line, then posts the parsed pairs', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(APPS)))
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <CreateSandboxDialog initial={{ source: 'app:web', ref: 'main' }} />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    const field = await screen.findByLabelText('Environment overrides')
    const submit = () => {
      fireEvent.submit(screen.getByRole('form'))
    }
    fireEvent.change(field, { target: { value: 'A=1\nnope' } })
    await vi.waitFor(() => {
      submit()
      expect(screen.getByText('Line 2 must be KEY=VALUE.')).toBeTruthy()
    })
    fireEvent.change(field, { target: { value: 'A=1\n\nURL=x=y' } })
    submit()
    await vi.waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
        env: { A: '1', URL: 'x=y' },
      })
    })
  })
})
