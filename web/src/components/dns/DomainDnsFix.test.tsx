import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/dnsSetup.json'
import { DomainDnsFix } from './DomainDnsFix'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))
vi.mock('../../hooks/useHubStepUp', () => ({
  useHubStepUp: () => ({ run: (a: () => Promise<void>) => a(), dialog: null }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dnsSetup: en } },
  defaultNS: 'dnsSetup',
  interpolation: { escapeValue: false },
})

const record = { name: 'app', type: 'A', value: '203.0.113.7' }

function mockApi(dns: object, writes: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const json = (b: unknown) =>
        new Response(JSON.stringify(b), { status: 200 })
      if (url.includes('dns-provider')) return json({ connected: true })
      if (url.includes('/domains/publish'))
        return json({
          manual: true,
          advice: { recommended: 'direct' },
          changes: [],
        })
      if (url.includes('/go-live/plan'))
        return json({ plans: [{ plan_hash: 'h1', dns: [dns] }] })
      writes.push(JSON.parse(init?.body as string))
      return json({ dns: [{ dns: 'created' }] })
    }),
  )
}

function show() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DomainDnsFix app="web" domain="app.example.com" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('DomainDnsFix', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('creates the planned record in one click', async () => {
    const writes: unknown[] = []
    mockApi({ planned: 'created', record }, writes)
    show()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Create DNS record' }),
    )
    expect(
      await screen.findByText(/Waiting for DNS to update/),
    ).toBeInTheDocument()
    expect(writes).toMatchObject([{ replace: false, plan_hash: 'h1' }])
  })

  it('shows the old record and needs a confirm to replace it', async () => {
    const writes: unknown[] = []
    mockApi(
      {
        planned: 'conflict',
        record,
        replaced: [{ ...record, value: '198.51.100.1' }],
      },
      writes,
    )
    show()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Replace DNS record' }),
    )
    expect(screen.getByText('A app.example.com -> 198.51.100.1')).toBeVisible()
    expect(writes).toHaveLength(0)
    await userEvent.click(
      screen.getByRole('button', { name: 'Confirm replace' }),
    )
    expect(
      await screen.findByText(/Waiting for DNS to update/),
    ).toBeInTheDocument()
    expect(writes).toMatchObject([{ replace: true }])
  })

  it('publishes through the tunnel with the reviewed plan hash', async () => {
    const writes: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const json = (b: unknown) =>
          new Response(JSON.stringify(b), { status: 200 })
        if (url.includes('dns-provider')) return json({ connected: true })
        if (!url.includes('/domains/publish')) return json({})
        const body = JSON.parse(init?.body as string) as { dry_run: boolean }
        if (!body.dry_run) writes.push(body)
        return json({
          advice: { recommended: 'tunnel' },
          tunnel_name: 'apps',
          target: 'http://192.0.2.10:5000',
          plan_hash: 't1',
          changes: [{ id: 'dns_record', action: 'create' }],
        })
      }),
    )
    show()
    expect(
      await screen.findByText(
        'Publishes http://192.0.2.10:5000 to the public internet.',
      ),
    ).toBeVisible()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Publish through tunnel' }),
    )
    expect(
      await screen.findByText(/Waiting for DNS to update/),
    ).toBeInTheDocument()
    expect(writes).toMatchObject([{ plan_hash: 't1' }])
  })

  it('shows why publishing is refused and offers no record', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const json = (b: unknown, status = 200) =>
          new Response(JSON.stringify(b), { status })
        if (url.includes('dns-provider')) return json({ connected: true })
        if (url.includes('/domains/publish'))
          return json(
            { error: 'target_refused', message: 'add a sign-in first' },
            409,
          )
        return json({ plans: [{ dns: [{ planned: 'created', record }] }] })
      }),
    )
    show()
    expect(
      await screen.findByText('Not published: add a sign-in first'),
    ).toBeVisible()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
