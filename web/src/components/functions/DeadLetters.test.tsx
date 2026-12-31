import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DeadLetters } from './DeadLetters'

const invocations = ['a', 'b', 'c'].map((id) => ({
  id,
  function: 'fn',
  method: 'POST',
  path: '/',
  attempts: 3,
  max_attempts: 3,
}))

describe('DeadLetters', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('retries every call even when one fails', async () => {
    const posted: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method !== 'POST')
          return Promise.resolve(Response.json({ invocations }))
        posted.push(url)
        return Promise.resolve(
          url.includes('/b/')
            ? Response.json({ error: 'nope' }, { status: 500 })
            : new Response(null, { status: 204 }),
        )
      }),
    )
    renderWithQueryI18n(<DeadLetters />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Retry all (3)' }),
    )
    await waitFor(() => {
      expect(posted).toHaveLength(3)
    })
  })

  it('asks first, then discards every call and survives one failure', async () => {
    const deleted: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method !== 'DELETE')
          return Promise.resolve(Response.json({ invocations }))
        deleted.push(url)
        return Promise.resolve(
          url.endsWith('/b')
            ? Response.json({ error: 'nope' }, { status: 500 })
            : new Response(null, { status: 204 }),
        )
      }),
    )
    renderWithQueryI18n(<DeadLetters />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Discard all (3)' }),
    )
    expect(deleted).toEqual([])
    await userEvent.click(screen.getByRole('button', { name: 'Discard all' }))
    await waitFor(() => {
      expect(deleted).toHaveLength(3)
    })
  })
})
