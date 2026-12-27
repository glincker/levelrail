import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import renewal from '../../locales/en/mailCertRenewal.json'
import en from '../../locales/en/mailServer.json'
import { MailCertCard } from './MailCertCard'

vi.mock('../env/StepUpDialog', () => ({ StepUpDialog: () => null }))
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { mailServer: en, mailCertRenewal: renewal } },
  interpolation: { escapeValue: false },
})

const cert = {
  app: 'mail',
  hostname: 'mail.example.com',
  source: 'self-signed',
  served: true,
  issuer: 'mail.example.com',
  not_after: '2027-03-24T00:00:00Z',
  days_left: 60,
  self_signed: false,
  restart_window: 'any time',
  next_step: '',
  renewal: { supported: true, auto_renew: false, pending: false } as Record<
    string,
    unknown
  >,
}

const plan = {
  app: 'mail',
  hostname: 'mail.example.com',
  plan_hash: 'seen',
  ready: true,
  needs_admin: false,
  auto_renew: true,
  changes: [{ code: 'auto_renew', before: 'disabled', after: 'enabled' }],
  checks: [] as object[],
  restart_window: 'any time',
  in_window: true,
}

afterEach(() => vi.unstubAllGlobals())

function setup(shown: object, end: Record<string, unknown>) {
  let current = cert
  const sent: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method !== 'POST')
        return Promise.resolve(Response.json(current))
      const body = JSON.parse(init.body as string) as Record<string, unknown>
      sent.push(body)
      if (body.dry_run) return Promise.resolve(Response.json(shown))
      const state = { ...cert.renewal, run_id: 'run-1', auto_renew: true }
      current = { ...cert, renewal: { ...state, ...end } }
      return Promise.resolve(
        Response.json({
          app: 'mail',
          run_id: 'run-1',
          message: '',
          renewal: { ...state, pending: true, phase: 'ordering' },
        }),
      )
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <MailCertCard installed />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return sent
}

const open = async () =>
  userEvent.click(
    await screen.findByRole('button', { name: renewal.action.start }),
  )

describe('MailCertCard', () => {
  it('confirms the plan that was shown and reports the result of its own run', async () => {
    const sent = setup(plan, { phase: 'installed', pending: false })
    await open()
    const start = await screen.findByRole('button', { name: renewal.start })
    await waitFor(() => expect(start.hasAttribute('disabled')).toBe(false))
    await userEvent.click(start)
    expect(await screen.findByText(/now serves a trusted/)).toBeTruthy()
    expect(sent.at(-1)).toMatchObject({ plan_hash: 'seen', auto_renew: true })
  })

  it('does not start while a check fails and says what to do', async () => {
    setup(
      {
        ...plan,
        ready: false,
        checks: [
          {
            code: 'dns',
            state: 'fail',
            detail: 'Points elsewhere',
            fix: 'Change the A record',
          },
        ],
      },
      {},
    )
    await open()
    expect(await screen.findByText('Change the A record')).toBeTruthy()
    expect(
      screen
        .getByRole('button', { name: renewal.start })
        .hasAttribute('disabled'),
    ).toBe(true)
  })

  it('names what stays on when the run failed and how to remove it', async () => {
    setup(plan, {
      phase: 'failed',
      pending: false,
      failure_code: 'order_failed',
      left_on: [
        {
          code: 'web_address',
          name: 'mail.example.com',
          command: 'cli apps domains remove mail mail.example.com',
        },
      ],
    })
    await open()
    const start = await screen.findByRole('button', { name: renewal.start })
    await waitFor(() => expect(start.hasAttribute('disabled')).toBe(false))
    await userEvent.click(start)
    expect(
      (await screen.findAllByText(/apps domains remove mail/)).length,
    ).toBeGreaterThan(0)
    expect(
      screen.getAllByRole('button', { name: 'codeBlock.copy' }).length,
    ).toBeGreaterThan(0)
  })
})
