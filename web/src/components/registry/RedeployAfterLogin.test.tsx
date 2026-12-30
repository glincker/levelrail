import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import registryEn from '../../locales/en/registryCredentials.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RedeployAfterLogin } from './RedeployAfterLogin'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['registryCredentials'],
  defaultNS: 'registryCredentials',
  resources: { en: { registryCredentials: registryEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

const denied = {
  outcome: 'failed',
  status: 'failed',
  source: 'image',
  failure: { code: 'registry_auth_failed' },
  registry_pull_denied: true,
}
const deploys: Record<string, object> = {
  web: { ...denied, id: 'd1', image: 'ghcr.io/o/web:2' },
  built: { ...denied, id: 'd2', image: '', source: 'git' },
  logs: { ...denied, id: 'd3', image: 'x:1', registry_pull_denied: false },
}

function mockApi() {
  const posts: { url: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      const app = /\/apps\/([^/]+)/.exec(url)?.[1] ?? ''
      let body: unknown = { name: app, image: 'ghcr.io/o/web:1' }
      if (url.endsWith('/usage')) body = { services: Object.keys(deploys) }
      else if (url.endsWith('/deploys/latest')) body = deploys[app]
      else if (init?.method === 'POST') {
        posts.push({ url, body: JSON.parse(init.body as string) as unknown })
      }
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  return posts
}

describe('RedeployAfterLogin', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('redeploys only refused pulls, and only after the click', async () => {
    const posts = mockApi()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <RedeployAfterLogin credentialId="rc1" open onOpenChange={vi.fn()} />
      </QueryClientProvider>,
    )
    const run = await screen.findByRole('button', { name: 'Redeploy these' })
    expect(screen.getByText(/has to be rebuilt/)).toBeTruthy()
    expect(screen.getByText(/Nothing shows/)).toBeTruthy()
    expect(posts).toHaveLength(0)

    await userEvent.click(run)
    expect(await screen.findByText('Deploy started.')).toBeTruthy()
    expect(posts).toHaveLength(1)
    expect(posts[0]?.url).toContain('/apps/web/deploys')
    expect(posts[0]?.body).toMatchObject({
      image: 'ghcr.io/o/web:2',
      confirm: false,
    })
  })
})
