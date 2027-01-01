import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { MaintenanceActions } from './MaintenanceActions'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MaintenanceActions', () => {
  it('sends one cancel on a double click', async () => {
    const fetchMock = vi.fn((_input: RequestInfo, init?: RequestInit) =>
      init?.method === 'POST'
        ? new Promise<Response>(() => {})
        : Promise.resolve(
            Response.json({
              runs: [
                {
                  id: 'r1',
                  schema: 'public',
                  table: 'orders',
                  action: 'analyze',
                  state: 'running',
                },
              ],
            }),
          ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <MaintenanceActions database="db" object="public.orders" />,
    )
    const cancel = await screen.findByRole('button', { name: 'Cancel' })
    await userEvent.click(cancel)
    await userEvent.click(cancel)
    expect(cancel).toBeDisabled()
    expect(
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST'),
    ).toHaveLength(1)
  })
})
