import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ServerAccounts } from './ServerAccounts'

const LIST = {
  supported: true,
  accounts: [],
  pending: [
    {
      id: 'undo_1',
      username: 'deploy',
      kind: 'lock',
      deadline: '2026-10-10T09:30:00Z',
    },
  ],
}

afterEach(() => vi.unstubAllGlobals())

describe('ServerAccounts', () => {
  it.each(['Keep the change', 'Undo now'])(
    'sends one request when "%s" is clicked twice',
    async (name) => {
      const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
        init?.method === 'POST'
          ? new Promise<Response>(() => {})
          : Promise.resolve(jsonResponse(LIST)),
      )
      vi.stubGlobal('fetch', fetchMock)
      renderWithQueryI18n(<ServerAccounts nodeId="node_1" />)
      const button = await screen.findByRole('button', { name })
      await userEvent.click(button)
      await waitFor(() => expect(button).toBeDisabled())
      await userEvent.click(button)
      expect(
        fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST'),
      ).toHaveLength(1)
    },
  )
})
