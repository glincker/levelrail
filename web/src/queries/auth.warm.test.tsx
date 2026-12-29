import { act, renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { useFinishSignIn } from './auth'
import { clearStoredUsername } from '../lib/authStore'
import { createTestQueryClient } from '@/test/testQueryClient'

const home = { id: '/' }
const navigate = vi.fn()
const loadRouteChunk = vi.fn(() => Promise.resolve())

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
  useRouter: () => ({ routesById: { '/': home }, loadRouteChunk }),
}))

describe('useFinishSignIn', () => {
  it('loads the home page code while the navigation is checked', () => {
    const client = createTestQueryClient()
    const { result } = renderHook(() => useFinishSignIn(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })
    act(() => {
      result.current({ username: 'dana' })
    })
    expect(loadRouteChunk).toHaveBeenCalledWith(home)
    expect(navigate).toHaveBeenCalledWith({ to: '/' })
    clearStoredUsername()
  })
})
