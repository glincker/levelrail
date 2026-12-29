import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { RecreateReadCopyAction } from './RecreateReadCopyAction'

const root = vi.fn(() => true)
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root() }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

function stubFetch(remaining: unknown[], removeStatus = 202) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push(`${method} ${url}`)
      if (method === 'DELETE' && removeStatus !== 202) {
        return Promise.resolve(
          new Response(JSON.stringify({ error: 'primary is down' }), {
            status: removeStatus,
          }),
        )
      }
      return Promise.resolve(
        new Response(JSON.stringify({ copies: remaining })),
      )
    }),
  )
  return calls
}

async function confirm() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RecreateReadCopyAction
          item={{} as AttentionItem}
          feed={
            {
              subject: 'orders',
              params: { node: 'n1' },
            } as unknown as AttentionFeedItem
          }
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Recreate the read copy of orders' }),
  )
  await userEvent.click(screen.getByRole('button', { name: 'Recreate copy' }))
}

const base = '/api/v1/databases/orders/copies'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecreateReadCopyAction', () => {
  it('adds only after the old copy is gone', async () => {
    const calls = stubFetch([])
    await confirm()
    await waitFor(() => {
      expect(calls).toEqual([
        `DELETE ${base}/n1`,
        `GET ${base}`,
        `POST ${base}`,
      ])
    })
  })

  it('does not add while the old copy is still listed', async () => {
    const calls = stubFetch([{ node_id: 'n1', state: 'removing' }])
    await confirm()
    await waitFor(() => {
      expect(calls).toHaveLength(2)
    })
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
  })

  it('stops on a failed remove without forcing', async () => {
    const calls = stubFetch([], 409)
    await confirm()
    expect(await screen.findByText('primary is down')).toBeInTheDocument()
    expect(calls).toEqual([`DELETE ${base}/n1`])
  })

  it('is hidden for a user without root', () => {
    root.mockReturnValue(false)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RecreateReadCopyAction
          item={{} as AttentionItem}
          feed={{ params: { node: 'n1' } } as unknown as AttentionFeedItem}
        />
      </QueryClientProvider>,
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
