import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { MonitorForm } from './MonitorForm'

const url = () => document.querySelector('#monitor-url') as Element

afterEach(() => vi.unstubAllGlobals())

describe('MonitorForm test now', () => {
  it('shows the result without saving, and clears it on edit', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (path: string, init?: RequestInit) => {
        await Promise.resolve()
        if (init?.method === 'POST') posts.push(path)
        return new Response(
          JSON.stringify({ ok: false, latency_ms: 12, reason: 'refused' }),
        )
      }),
    )
    renderWithQueryI18n(<MonitorForm onDone={vi.fn()} />)
    fireEvent.change(url(), { target: { value: 'https://example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test now' }))
    expect(await screen.findByText(/failed after 12 ms.*refused/)).toBeTruthy()
    expect(posts).toEqual(['/api/v1/monitors/test'])
    fireEvent.change(url(), { target: { value: 'https://example.org' } })
    expect(screen.queryByText(/refused/)).toBeNull()
  })
})
