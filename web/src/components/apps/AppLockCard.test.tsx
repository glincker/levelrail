import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AppLockCard } from './AppLockCard'

vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppLockCard', () => {
  it('locks with the typed reason', async () => {
    const puts: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const put = init?.method === 'PUT'
        if (put) puts.push(init.body)
        const body = put
          ? { protected: true, protection: { reason: 'demo week' } }
          : { protected: false }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQueryI18n(<AppLockCard appName="web" />)
    await userEvent.type(await screen.findByRole('textbox'), 'demo week')
    await userEvent.click(screen.getByRole('button'))
    await waitFor(() => {
      expect(puts).toEqual(['{"reason":"demo week"}'])
    })
  })
})
