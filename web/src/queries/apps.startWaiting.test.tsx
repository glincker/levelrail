import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { useStartApp } from './apps'

vi.mock('react-i18next', async (orig) => ({
  ...(await orig<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

describe('useStartApp', () => {
  it('offers a deploy when saved changes still wait', async () => {
    const add = vi.spyOn(toast, 'add')
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({ name: 'web', saved_changes_waiting: 2 }),
      }),
    )
    const client = new QueryClient()
    const { result } = renderHook(() => useStartApp(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })
    result.current.mutate('web')
    await waitFor(() => {
      expect(add).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'appPower.savedWaiting' }),
      )
    })
    vi.unstubAllGlobals()
  })
})
