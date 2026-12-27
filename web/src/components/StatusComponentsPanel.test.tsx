import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '@/test/renderWithQuery'
import { StatusComponentsPanel } from './StatusComponentsPanel'

const row = (id: string, display_name: string) => ({
  id,
  kind: 'app',
  target: display_name.toLowerCase(),
  display_name,
  position: 0,
})

describe('StatusComponentsPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps focus on the name field after a saved rename', async () => {
    let name = 'Web'
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          name = 'Website'
          return Promise.resolve(Response.json({}))
        }
        return Promise.resolve(
          Response.json(
            (input as string).endsWith('/components') ? [row('a', name)] : [],
          ),
        )
      }),
    )
    renderWithQuery(<StatusComponentsPanel />)

    const input = (await screen.findAllByLabelText('Public name of Web'))[0]!
    input.focus()
    fireEvent.change(input, { target: { value: 'Website' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => {
      expect(input).toHaveAccessibleName('Public name of Website')
    })
    expect(input).toHaveFocus()
  })

  it('shows a monitor component by the monitor name', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input as string
        if (url.endsWith('/monitors')) {
          return Promise.resolve(
            Response.json([{ id: 'mon_1', name: 'Checkout ping' }]),
          )
        }
        return Promise.resolve(
          Response.json(
            url.endsWith('/components')
              ? [{ ...row('a', 'Shop'), kind: 'monitor', target: 'mon_1' }]
              : [],
          ),
        )
      }),
    )
    renderWithQuery(<StatusComponentsPanel />)
    expect((await screen.findAllByText('Checkout ping'))[0]).toBeInTheDocument()
  })

  it('renames in place and reorders by rewriting positions', async () => {
    const puts: { url: string; body: unknown }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input as string
        if (init?.method === 'PUT') {
          puts.push({ url, body: JSON.parse(init.body as string) })
          return Promise.resolve(Response.json({}))
        }
        if (url.endsWith('/components')) {
          return Promise.resolve(
            Response.json([row('a', 'Web'), row('b', 'Api')]),
          )
        }
        return Promise.resolve(Response.json([]))
      }),
    )
    renderWithQuery(<StatusComponentsPanel />)

    const input = (await screen.findAllByLabelText('Public name of Web'))[0]!
    fireEvent.change(input, { target: { value: 'Website' } })
    fireEvent.blur(input)
    await waitFor(() => {
      expect(puts[0]?.body).toMatchObject({ display_name: 'Website' })
    })

    fireEvent.click(screen.getAllByRole('button', { name: 'Move Api up' })[0]!)
    await waitFor(() => {
      expect(puts.at(-1)?.url).toContain('/components/a')
    })
    expect(puts.at(-1)?.body).toMatchObject({ position: 1 })
  })
})
