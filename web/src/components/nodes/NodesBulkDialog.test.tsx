import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { NodeResource } from '../../types/nodeDetail'
import NodesBulkDialog from './NodesBulkDialog'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const nodes = [
  { id: 'n1', name: 'web-1' },
  { id: 'n2', name: 'web-2' },
] as NodeResource[]

describe('NodesBulkDialog', () => {
  it('schedules one window per picked server and reports a failure', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response('{}', {
          status: init?.method === 'POST' && url.includes('/n2/') ? 409 : 201,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<NodesBulkDialog nodes={nodes} onClose={() => {}} />)
    const user = userEvent.setup()
    await user.click(screen.getByRole('checkbox', { name: 'Select all' }))
    await user.click(
      screen.getByRole('button', { name: 'Schedule maintenance' }),
    )
    expect(await screen.findByText(/^Failed:/)).toBeInTheDocument()
    expect(screen.getByText('Done')).toBeInTheDocument()
    await waitFor(() => {
      const posted = fetchMock.mock.calls
        .filter((c) => c[1]?.method === 'POST')
        .map((c) => c[0])
      expect(posted).toEqual([
        '/api/v1/nodes/n1/maintenance',
        '/api/v1/nodes/n2/maintenance',
      ])
    })
  })
})
