import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ConnectForm } from './ConnectForm'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ConnectForm narrower token', () => {
  it('shows the 409 and resends with allow_narrower after the confirm', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_url: string, init?: RequestInit) => {
        await Promise.resolve()
        bodies.push(typeof init?.body === 'string' ? init.body : '')
        if (bodies.length === 1) {
          return new Response(
            JSON.stringify({
              error: 'the new token has fewer rights than the stored one: dns',
              code: 'token_narrower',
              lost: ['dns'],
            }),
            { status: 409 },
          )
        }
        return new Response(JSON.stringify({ connected: true }))
      }),
    )
    renderWithQueryI18n(<ConnectForm disabled={false} replacing />)
    fireEvent.change(screen.getByLabelText(/token/i), {
      target: { value: 'tok-narrow' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Replace' }))
    const confirm = await screen.findByRole('button', {
      name: 'Replace anyway',
    })
    expect(screen.getByRole('alert').textContent).toContain('dns')
    fireEvent.click(confirm)
    await waitFor(() => expect(bodies).toHaveLength(2))
    const sent = bodies.map((b) => JSON.parse(b) as { allow_narrower: boolean })
    expect(sent[0]?.allow_narrower).toBe(false)
    expect(sent[1]?.allow_narrower).toBe(true)
  })
})
