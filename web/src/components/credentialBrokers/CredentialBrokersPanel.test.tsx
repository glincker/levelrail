import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CredentialBrokersPanel } from './CredentialBrokersPanel'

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

const route = {
  name: 'openai',
  upstream: 'https://api.openai.com',
  header: 'Authorization',
  stored_key: 'OPENAI_API_KEY',
}

describe('CredentialBrokersPanel', () => {
  it('lists routes and removes one after confirm', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : json({ app_name: 'web', routes: [route] }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CredentialBrokersPanel appName="web" />)
    const user = userEvent.setup()
    expect(await screen.findByText('https://api.openai.com')).toBeVisible()
    await user.click(screen.getByRole('button', { name: /openai/i }))
    await user.click(
      await screen.findByRole('button', { name: 'Remove route' }),
    )
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/credential-brokers/openai',
      { method: 'DELETE' },
    )
  })

  it('disables the add row without the ability', async () => {
    abilities.write = false
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ app_name: 'web', routes: [] }))),
    )
    renderWithQueryI18n(<CredentialBrokersPanel appName="web" />)
    expect(await screen.findByText(/No broker routes/)).toBeVisible()
    expect(screen.getByRole('button', { name: 'Add route' })).toBeDisabled()
  })
})
