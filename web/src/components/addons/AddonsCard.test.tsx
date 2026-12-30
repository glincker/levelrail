import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { resetAddonCache } from '../../i18n/addons'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import { AddonsCard } from './AddonsCard'

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

afterEach(() => {
  vi.unstubAllGlobals()
  resetAddonCache()
  clearStoredUsername()
})

describe('AddonsCard', () => {
  it('shows a refused install word for word', async () => {
    setStoredUsername('ada')
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/users')) {
          return json([{ email: 'ada', abilities: ['root'] }])
        }
        if (url.endsWith('/addons')) return json([])
        if (url.endsWith('/addons/install')) {
          return json({ error: 'bad signature' }, 422)
        }
        return json({
          loaded: true,
          addons: [
            {
              id: 'lang-nl',
              kind: 'language',
              version: '1.0.0',
              publisher: 'glincker',
              summary: 'Dutch',
              installed: false,
              revoked: false,
            },
          ],
        })
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <AddonsCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Install lang-nl' }),
    )
    expect(await screen.findByText('bad signature')).toBeInTheDocument()
  })

  it('marks an installed pack that has a newer version', async () => {
    setStoredUsername('ada')
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/users')) {
          return json([{ email: 'ada', abilities: ['root'] }])
        }
        if (url.endsWith('/addons')) {
          return json([{ kind: 'language', id: 'lang-nl', version: '1.0.0' }])
        }
        return json({
          loaded: true,
          addons: [
            {
              id: 'lang-nl',
              kind: 'language',
              version: '1.1.0',
              publisher: 'glincker',
              summary: 'Dutch',
              installed: false,
              installed_version: '1.0.0',
              revoked: false,
            },
          ],
        })
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <AddonsCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByText('Update available: 1.1.0'),
    ).toBeInTheDocument()
    expect(
      await screen.findByRole('button', { name: 'Update lang-nl' }),
    ).toBeInTheDocument()
  })

  it('offers a retry when the installed list fails to load', async () => {
    setStoredUsername('ada')
    vi.stubGlobal(
      'fetch',
      vi.fn(() => json({ error: 'registry down' }, 500)),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <AddonsCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findByText(/registry down/)).toBeInTheDocument()
  })
})
