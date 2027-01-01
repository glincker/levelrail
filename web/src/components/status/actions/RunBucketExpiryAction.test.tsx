import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { RunBucketExpiryAction } from './RunBucketExpiryAction'
import type { FixActionProps } from './shared'

const abilities = vi.hoisted(() => ({ write: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => abilities.write }),
}))

const props = {
  item: {},
  feed: { id: 'x', subject: 'media', params: { bucket_id: 'b1' } },
} as unknown as FixActionProps

afterEach(() => {
  abilities.write = true
  vi.unstubAllGlobals()
})

describe('RunBucketExpiryAction', () => {
  it('asks to confirm, then runs expiry', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ deleted: 1, bytes: 2 }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<RunBucketExpiryAction {...props} />)
    await userEvent.click(screen.getByRole('button', { name: /media/ }))
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run expiry now' }),
    )
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/b1/lifecycle/run'),
        expect.objectContaining({ method: 'POST' }),
      ),
    )
  })

  it('shows why a run failed and keeps the dialog open', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({ error: 'bucket is read-only' }, { status: 409 }),
        ),
      ),
    )
    renderWithQueryI18n(<RunBucketExpiryAction {...props} />)
    await userEvent.click(screen.getByRole('button', { name: /media/ }))
    const confirm = await screen.findByRole('button', {
      name: 'Run expiry now',
    })
    await userEvent.click(confirm)
    expect(await screen.findByText(/bucket is read-only/)).toBeInTheDocument()
    expect(confirm).toBeInTheDocument()
  })

  it('is hidden without write ability', () => {
    abilities.write = false
    renderWithQueryI18n(<RunBucketExpiryAction {...props} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
