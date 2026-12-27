import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { DatabaseExtensionsPanel } from './DatabaseExtensionsPanel'

const abilities = vi.hoisted(() => ({ write: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => abilities.write }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  abilities.write = true
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const list = {
  database: 'main',
  extensions: [
    { name: 'vector', default_version: '0.8.0', installed: false },
    {
      name: 'pg_trgm',
      default_version: '1.6',
      installed_version: '1.6',
      installed: true,
    },
  ],
}

describe('DatabaseExtensionsPanel', () => {
  it('enables an extension with PUT', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? json({ name: 'vector', default_version: '0.8.0', installed: true })
          : json(list),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <DatabaseExtensionsPanel database="main" engine="postgres" />,
    )
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Enable vector' }),
    )
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/databases/main/extensions/vector',
      { method: 'PUT' },
    )
  })

  it('does not fetch for other engines', () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DatabaseExtensionsPanel database="c" engine="redis" />)
    expect(screen.getByText(/PostgreSQL databases only/)).toBeVisible()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('hides write actions without the ability', async () => {
    abilities.write = false
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json(list))),
    )
    renderWithQueryI18n(
      <DatabaseExtensionsPanel database="main" engine="postgres" />,
    )
    expect(await screen.findByText('vector')).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Enable vector' })).toBeNull()
  })

  it('offers a retry when the list fails to load', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(json({ error: 'boom' }, 403)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <DatabaseExtensionsPanel database="main" engine="postgres" />,
    )
    const retry = await screen.findByRole(
      'button',
      { name: 'Retry' },
      { timeout: 4000 },
    )
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})
