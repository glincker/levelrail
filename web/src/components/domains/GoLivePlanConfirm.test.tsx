import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import attachEn from '../../locales/en/domainAttach.json'
import domainsEn from '../../locales/en/domains.json'
import { useRunGoLive } from '../../queries/goLive'
import { createTestQueryClient } from '@/test/testQueryClient'
import { GoLivePlanConfirm } from './GoLivePlanConfirm'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['domains', 'domainAttach'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn, domainAttach: attachEn } },
  interpolation: { escapeValue: false },
})

function Harness() {
  const run = useRunGoLive('web', 'shop.example.com')
  return <GoLivePlanConfirm app="web" domain="shop.example.com" run={run} />
}

describe('GoLivePlanConfirm', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends the shown hash and asks again when the plan changed', async () => {
    const sent: unknown[] = []
    let value = '203.0.113.1'
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        const reply = (body: unknown, status = 200) =>
          Promise.resolve(new Response(JSON.stringify(body), { status }))
        if (!url.endsWith('/go-live/plan')) {
          sent.push(JSON.parse(init?.body as string))
          value = '203.0.113.2'
          return reply(
            {
              error: 'the plan changed since you reviewed it, review it again',
            },
            409,
          )
        }
        const record = { type: 'A', name: 'shop', value }
        return reply({
          plans: [
            {
              plan_hash: value,
              dns: [{ domain: 'shop.example.com', dns: 'preview', record }],
            },
          ],
        })
      }),
    )
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <Harness />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText(/203\.0\.113\.1/)).toBeInTheDocument()
    expect(sent).toEqual([])
    await user.click(screen.getByRole('button'))
    expect(await screen.findByText(/203\.0\.113\.2/)).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('The plan changed')
    expect(sent).toEqual([{ plan_hash: '203.0.113.1' }])
  })
})
