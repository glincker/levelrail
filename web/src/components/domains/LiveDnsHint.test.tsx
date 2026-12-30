import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import domainsEn from '../../locales/en/domains.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { LiveDnsHint } from './LiveDnsHint'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domains'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn } },
  interpolation: { escapeValue: false },
})

function reply(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200 })
}

function stubDns(
  answers: Record<string, string[] | 'error' | Promise<Response>>,
  address: Record<string, string> = { ipv4: '203.0.113.10' },
) {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const url = new URL(input as string, 'http://x')
    if (url.pathname === '/api/v1/system/server-address') {
      return Promise.resolve(reply(address))
    }
    const found = answers[url.searchParams.get('name') ?? '']
    if (found instanceof Promise) return found
    return Promise.resolve(reply(answer(found ?? [])))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function answer(values: string[] | 'error') {
  return {
    answers: [
      values === 'error'
        ? { server: 'a', source: 'resolver', ttl: 0, error: 'timeout' }
        : { server: 'a', source: 'resolver', ttl: 60, values },
    ],
  }
}

function view(client: QueryClient, domains: string[]) {
  return (
    <QueryClientProvider client={client}>
      <LiveDnsHint domains={domains} />
    </QueryClientProvider>
  )
}

const WAIT = { timeout: 3000 }

describe('LiveDnsHint', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([
    [['203.0.113.10'], /points to this server\./i],
    [['198.51.100.7'], /198\.51\.100\.7.*203\.0\.113\.10/],
    [[], /no record yet/i],
    [['104.16.1.1'], /cannot tell.*proxy/i],
    ['error' as const, /cannot tell/i],
  ])('reads %j', async (values, text) => {
    stubDns({ 'app.example.com': values })
    render(view(createTestQueryClient(), ['app.example.com']))
    expect(await screen.findByText(text, {}, WAIT)).toBeTruthy()
  })

  it('cannot tell without a server address', async () => {
    stubDns({ 'app.example.com': ['198.51.100.7'] }, {})
    render(view(createTestQueryClient(), ['app.example.com']))
    expect(
      await screen.findByText(/address is unknown/i, {}, WAIT),
    ).toBeTruthy()
  })

  it('ignores the answer for an older value', async () => {
    let release: (r: Response) => void = () => undefined
    const slow = new Promise<Response>((resolve) => {
      release = resolve
    })
    const fetchMock = stubDns({ 'old.example.com': slow })
    const client = createTestQueryClient()
    const { rerender } = render(view(client, ['old.example.com']))
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some((c) => (c[0] as string).includes('old.')),
      ).toBe(true)
    }, WAIT)
    rerender(view(client, ['new.example.com']))
    release(reply(answer(['203.0.113.10'])))
    expect(await screen.findByText(/no record yet/i, {}, WAIT)).toBeTruthy()
    expect(screen.queryByText(/points to this server\./i)).toBeNull()
  })
})
