import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SyncPipelineAction } from './SyncPipelineAction'
import type { FixActionProps } from './shared'

const abilities = vi.hoisted(() => ({ write: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => abilities.write }),
}))

const props = {
  item: {},
  feed: { id: 'x', subject: 'web', params: { app: 'web' } },
} as unknown as FixActionProps

afterEach(() => {
  abilities.write = true
  vi.unstubAllGlobals()
})

describe('SyncPipelineAction', () => {
  it('syncs in place', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ sha: 'a', items: [] }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<SyncPipelineAction {...props} />)
    await userEvent.click(screen.getByRole('button', { name: /web/ }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/pipeline-sync',
        expect.objectContaining({ method: 'POST' }),
      ),
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'repository unreachable' }), {
            status: 502,
          }),
        ),
      ),
    )
    renderWithQueryI18n(<SyncPipelineAction {...props} />)
    await userEvent.click(screen.getByRole('button', { name: /web/ }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'repository unreachable',
    )
  })

  it('is hidden without write ability', () => {
    abilities.write = false
    renderWithQueryI18n(<SyncPipelineAction {...props} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
