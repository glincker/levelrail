import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CloudAccountAccess } from './CloudAccountAccess'

afterEach(() => vi.unstubAllGlobals())

describe('CloudAccountAccess', () => {
  it('names who loses access before revoking a grant', async () => {
    const methods: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        methods.push(init?.method ?? 'GET')
        return Promise.resolve(
          Response.json([
            {
              id: 'g1',
              principal_type: 'user',
              principal_id: 'u-42',
              actions: ['view'],
            },
          ]),
        )
      }),
    )
    renderWithQueryI18n(<CloudAccountAccess accountId="a1" canShare />)
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Revoke access for u-42' }),
    )
    expect(await screen.findByText('Revoke access for u-42?')).toBeVisible()
    expect(methods).not.toContain('DELETE')
  })
})
