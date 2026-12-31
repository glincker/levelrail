import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AlertSilencesPanel } from './AlertSilencesPanel'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

describe('AlertSilencesPanel new silence dialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each(['success', 'cancel'])('reopens empty after %s', async (path) => {
    const user = userEvent.setup()
    const posted: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        let body: unknown = []
        if (init?.method === 'POST') {
          posted.push(JSON.parse(init.body as string))
          body = { id: 's1' }
        } else if (url.endsWith('/api/v1/apps')) body = [{ name: 'web' }]
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQueryI18n(<AlertSilencesPanel />)
    const openDialog = async () => {
      const [button] = await screen.findAllByRole('button', {
        name: /new silence/i,
      })
      await user.click(button as HTMLElement)
      return screen.findByRole('dialog')
    }

    await openDialog()
    // An invalid duration leaves a form error behind for the cancel path.
    await user.click(await screen.findByRole('checkbox', { name: 'web' }))
    const duration = screen.getByRole('textbox', { name: /duration/i })
    await user.clear(duration)
    await user.type(duration, path === 'success' ? '2h' : 'soon')
    await user.click(screen.getByRole('button', { name: /^create/i }))
    if (path === 'cancel') {
      await screen.findByRole('alert')
      await user.click(screen.getByRole('button', { name: /cancel/i }))
    }
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    if (path === 'success') {
      expect(posted).toContainEqual(
        expect.objectContaining({
          matchers: { apps: ['web'], nodes: [], kinds: [], severities: [] },
        }),
      )
    }
    await openDialog()

    expect(
      await screen.findByRole('checkbox', { name: 'web' }),
    ).not.toBeChecked()
    expect(screen.getByRole('textbox', { name: /duration/i })).toHaveValue('1h')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('AlertSilencesPanel extend', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('creates the longer replacement before ending the old silence', async () => {
    const user = userEvent.setup()
    const calls: [string, unknown][] = []
    const row = {
      id: 's1',
      matchers: { apps: ['web'] },
      starts_at: '2026-01-01T00:00:00Z',
      ends_at: '2026-01-01T01:00:00Z',
      created_by: 'dana',
      created_at: '2026-01-01T00:00:00Z',
      reason: 'migration',
      status: 'active',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        const method = init?.method ?? 'GET'
        if (method !== 'GET') {
          calls.push([
            method,
            method === 'POST' ? JSON.parse(init?.body as string) : null,
          ])
        }
        return Promise.resolve(
          new Response(JSON.stringify(method === 'GET' ? [row] : row)),
        )
      }),
    )
    renderWithQueryI18n(<AlertSilencesPanel />)
    const [button] = await screen.findAllByRole('button', {
      name: /extend 1h/i,
    })
    await user.click(button as HTMLElement)
    await waitFor(() => {
      expect(calls).toHaveLength(2)
    })
    expect(calls).toEqual([
      [
        'POST',
        {
          matchers: { apps: ['web'] },
          reason: 'migration',
          ends_at: '2026-01-01T02:00:00.000Z',
        },
      ],
      ['DELETE', null],
    ])
  })
})
