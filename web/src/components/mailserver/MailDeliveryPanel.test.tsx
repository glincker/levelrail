import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/mailDelivery.json'
import MailDeliveryPanel from './MailDeliveryPanel'

vi.mock('../env/StepUpDialog', () => ({ StepUpDialog: () => null }))
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { mailDelivery: en } },
  interpolation: { escapeValue: false },
})

const message = (id: number, cause: string, extra = {}) => ({
  id,
  domain: 'far.example',
  cause,
  attempts: 3,
  queued: '2026-12-24T08:00:00Z',
  next_attempt: '2026-12-24T12:00:00Z',
  hold: false,
  last_try: false,
  answer: '550 5.1.1 <b>User unknown</b>',
  ...extra,
})

const group = (cause: string, action: string, messages: object[]) => ({
  cause,
  action,
  summary: '',
  next_step: '',
  count: messages.length,
  held: 0,
  last_try: 0,
  oldest: '2026-12-24T08:00:00Z',
  domains: [{ domain: 'far.example', count: messages.length }],
  messages,
})

const delivery = {
  app: 'mail',
  queue: {
    total: 3,
    stuck: 3,
    held: 1,
    sending: 0,
    truncated: false,
    groups: [
      group('reverse_name', 'set_reverse_name', [
        message(1, 'reverse_name'),
        message(2, 'reverse_name', { hold: true }),
      ]),
      group('unknown_address', 'give_up', [message(4, 'unknown_address')]),
    ],
  },
  check: null,
  broken: [],
  can_act: true,
  retry_window_minutes: 15,
}

type Reply = { status?: number; body: unknown }

function setup(reply: (url: string, body: string) => Reply) {
  const calls: { url: string; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const body = typeof init?.body === 'string' ? init.body : ''
      calls.push({ url, body })
      const r = reply(url, body)
      return Promise.resolve(
        new Response(JSON.stringify(r.body), { status: r.status ?? 200 }),
      )
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <MailDeliveryPanel />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return calls
}

afterEach(() => vi.unstubAllGlobals())

describe('MailDeliveryPanel', () => {
  it('says the queue could not be read instead of nothing stuck', async () => {
    setup(() => ({ status: 502, body: { error: 'mail server down' } }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'could not be read',
    )
    expect(screen.queryByText(en.nothingStuck)).toBeNull()
  })

  it('sends one cause again and reports what became of it', async () => {
    const calls = setup((url) => {
      if (url.endsWith('/queue/retry')) return { body: { ids: [1] } }
      if (url.includes('ids=1'))
        return {
          body: {
            ...delivery,
            follow: { asked: 1, left: 1, sending: 0, waiting: 0, failed: 0 },
          },
        }
      return { body: delivery }
    })
    await userEvent.click(
      await screen.findByRole('button', { name: /Reverse name.*send 1 again/ }),
    )
    expect(await screen.findByRole('status')).toHaveTextContent(
      '1 left the queue',
    )
    const sent = calls.find((c) => c.url.endsWith('/queue/retry'))
    expect(JSON.parse(sent?.body ?? '{}')).toMatchObject({
      cause: 'reverse_name',
      include_last_try: false,
    })
  })

  it('gives up only on the plan that was shown', async () => {
    const calls = setup((url) =>
      url.endsWith('/queue/drop')
        ? {
            body: {
              app: 'mail',
              count: 1,
              held: 0,
              skipped: 0,
              messages: [message(4, 'unknown_address')],
              plan_hash: 'h1',
              changed: 1,
            },
          }
        : { body: delivery },
    )
    await userEvent.click(
      await screen.findByRole('button', { name: /does not exist: give up/ }),
    )
    const confirm = await screen.findByRole('button', { name: 'Give up on 1' })
    await waitFor(() => expect(confirm).toBeEnabled())
    await userEvent.click(confirm)
    await screen.findByText(/Gave up on 1 messages/)
    const drops = calls.filter((c) => c.url.endsWith('/queue/drop'))
    expect(JSON.parse(drops[0]?.body ?? '{}')).toMatchObject({ dry_run: true })
    expect(JSON.parse(drops[1]?.body ?? '{}')).toMatchObject({
      ids: [4],
      plan_hash: 'h1',
    })
  })
})
