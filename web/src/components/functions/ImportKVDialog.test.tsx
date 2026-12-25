import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse } from '../../test/newSurfacesI18n'
import ImportKVDialog from './ImportKVDialog'

vi.mock('@tanstack/react-router', () => ({ useBlocker: vi.fn() }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const list = {
  enabled: true,
  count: 1,
  bytes: 4,
  limits: {
    max_key_bytes: 16,
    max_value_bytes: 32,
    max_keys: 10,
    max_total_bytes: 200,
    max_ttl_seconds: 3600,
  },
  keys: [{ key: 'a', size: 3, updated_at: '2026-10-21T12:00:00Z' }],
}

describe('ImportKVDialog', () => {
  it('shows the plan with old values and writes only new keys by default', async () => {
    const puts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push(init?.body as string)
          return Promise.resolve(new Response(null, { status: 204 }))
        }
        if (url.includes('/value?key=')) {
          return Promise.resolve(
            jsonResponse({ key: 'a', value: 'old', size: 3 }),
          )
        }
        return Promise.resolve(jsonResponse(list))
      }),
    )
    render(
      <NewSurfacesProviders>
        <ImportKVDialog name="hello" onClose={() => {}} />
      </NewSurfacesProviders>,
    )
    await userEvent.upload(
      screen.getByLabelText('JSON file'),
      new File(['{"a":"new","c":"x"}'], 'in.json', {
        type: 'application/json',
      }),
    )
    expect(await screen.findByText('Stored now: old')).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'Write keys (1)' }),
    )
    await waitFor(() =>
      expect(screen.getByText('Stored keys: 1.')).toBeVisible(),
    )
    expect(puts).toEqual(['{"key":"c","value":"x","ttl_seconds":0}'])
  })

  it('does not call a lost write stored when the expiry is missing', async () => {
    let written = false
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          written = true
          return Promise.resolve(jsonResponse({ error: 'bad gateway' }, 502))
        }
        if (url.includes('/value?key=')) {
          return Promise.resolve(
            written
              ? jsonResponse({ key: 'c', value: 'x', size: 1 })
              : jsonResponse({ error: 'no' }, 404),
          )
        }
        return Promise.resolve(jsonResponse(list))
      }),
    )
    render(
      <NewSurfacesProviders>
        <ImportKVDialog name="hello" onClose={() => {}} />
      </NewSurfacesProviders>,
    )
    await userEvent.upload(
      screen.getByLabelText('JSON file'),
      new File(['[{"key":"c","value":"x","ttl_seconds":60}]'], 'in.json', {
        type: 'application/json',
      }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Write keys (1)' }),
    )
    expect(await screen.findByText(/unconfirmed/)).toBeInTheDocument()
  })
})
