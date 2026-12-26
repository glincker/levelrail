import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SharedEnvSecretsCard } from './SharedEnvSecretsCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SharedEnvSecretsCard removal', () => {
  it('names the key and deletes only after confirming', async () => {
    const mock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      const data =
        !init?.method && url.endsWith('/env/all')
          ? [{ key: 'API_KEY', value: '', secret: true }]
          : []
      return Promise.resolve({
        ok: true,
        status: init?.method === 'DELETE' ? 204 : 200,
        json: () => Promise.resolve(data),
      } as unknown as Response)
    })
    vi.stubGlobal('fetch', mock)
    const deletes = () =>
      mock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    renderWithQueryI18n(<SharedEnvSecretsCard scope="project" id="p1" />)

    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove API_KEY' }),
    )
    expect(await screen.findByText('Remove API_KEY?')).toBeInTheDocument()
    expect(deletes()).toHaveLength(0)

    await userEvent.click(screen.getByRole('button', { name: 'Remove secret' }))
    await waitFor(() => {
      expect(deletes()).toHaveLength(1)
    })
  })
})

function stubShared(keys: string[], usage: unknown[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      let data: unknown = []
      if (url.endsWith('/env/usage')) data = usage
      else if (!init?.method && url.endsWith('/env/all')) {
        data = keys.map((key) => ({ key, value: '', secret: true }))
      }
      return Promise.resolve({
        ok: true,
        status: init?.method === 'PUT' ? 204 : 200,
        json: () => Promise.resolve(data),
      } as unknown as Response)
    }),
  )
}

describe('SharedEnvSecretsCard after a save', () => {
  it('offers to restart the apps that use the saved secret', async () => {
    stubShared([], [{ key: 'TOKEN', apps: ['web'], hidden_apps: 0 }])
    renderWithQueryI18n(<SharedEnvSecretsCard scope="project" id="p1" />)

    await userEvent.type(screen.getByLabelText('Key'), 'TOKEN')
    await userEvent.type(screen.getByLabelText('Value'), 'abc')
    await userEvent.click(
      screen.getByRole('button', { name: 'Save secret variable' }),
    )

    expect(
      await screen.findByRole('button', { name: 'Restart one at a time' }),
    ).toBeInTheDocument()
  })

  it('filters a long list by name', async () => {
    stubShared(Array.from({ length: 9 }, (_, i) => `KEY_${i}`))
    renderWithQueryI18n(<SharedEnvSecretsCard scope="project" id="p1" />)

    await userEvent.type(await screen.findByRole('searchbox'), 'key_3')

    expect(screen.getByText('KEY_3')).toBeInTheDocument()
    expect(screen.queryByText('KEY_4')).toBeNull()
  })
})
