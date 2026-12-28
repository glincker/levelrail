import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { ApplySecurityPatchesAction } from './ApplySecurityPatchesAction'

const canWrite = vi.fn(() => true)
vi.mock('@/hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => canWrite(),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

const upgrades = (targets: unknown[]) => ({
  version: '16.1',
  blockers: [],
  advice: { targets },
})
const patch = { version: '16.4', kind: 'patch', security: true }

function stubFetch() {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(url)
        const ok = !url.includes('/bad/')
        return Promise.resolve(
          new Response(JSON.stringify(ok ? {} : { error: 'disk full' }), {
            status: ok ? 200 : 409,
          }),
        )
      }
      return Promise.resolve(new Response(JSON.stringify(upgrades([patch]))))
    }),
  )
  return posts
}

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <ApplySecurityPatchesAction
          item={{} as AttentionItem}
          feed={{ params: { names: 'bad,pg' } } as unknown as AttentionFeedItem}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ApplySecurityPatchesAction', () => {
  it('sends nothing before confirm and names a failure without stopping', async () => {
    const posts = stubFetch()
    view()
    await userEvent.click(screen.getByRole('button', { name: 'Apply patches' }))
    expect(await screen.findByText('pg: 16.1 to 16.4')).toBeInTheDocument()
    expect(posts).toHaveLength(0)
    const buttons = screen.getAllByRole('button', { name: 'Apply patches' })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(await screen.findByText(/bad \(disk full\)/)).toBeInTheDocument()
    expect(posts).toHaveLength(2)
  })

  it('is hidden without write:sensitive', () => {
    canWrite.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
