import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useRegister } from './auth'
import { rememberSetupToken, rememberedSetupToken } from '../lib/setupTokenHash'
import { createTestQueryClient } from '@/test/testQueryClient'

const navigate = vi.fn()

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
  useRouter: () => ({}),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useRegister', () => {
  it('sends the first admin to setup and forgets the setup token', async () => {
    rememberSetupToken('tok1')
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve({ username: 'admin' }),
        } as unknown as Response),
      ),
    )
    const client = createTestQueryClient()
    const { result } = renderHook(() => useRegister(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })
    act(() => {
      result.current.mutate({
        username: 'admin',
        password: 'x'.repeat(16),
        setupToken: '',
      })
    })
    await waitFor(() => {
      expect(navigate).toHaveBeenCalledWith({ to: '/welcome' })
    })
    expect(rememberedSetupToken()).toBeUndefined()
  })
})
