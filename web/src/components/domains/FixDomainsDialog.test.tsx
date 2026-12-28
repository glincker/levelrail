import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/domains.json'
import { FixDomainsDialog } from './FixDomainsDialog'

// Set by a test to run between the first attempt and the replay after a step-up.
const stepUp = vi.hoisted(() => ({ between: null as (() => void) | null }))
vi.mock('../../hooks/useHubStepUp', () => ({
  useHubStepUp: () => ({
    settle: async (a: () => Promise<void>) => {
      if (!stepUp.between) return a()
      await a().catch(() => undefined)
      stepUp.between()
      return a()
    },
    dialog: null,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { domains: en } },
  defaultNS: 'domains',
  interpolation: { escapeValue: false },
})

const record = (value: string) => ({ name: 'x', type: 'A', value })

function mockApi(writes: { url: string; body: unknown }[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const json = (b: unknown) =>
        new Response(JSON.stringify(b), { status: 200 })
      const body = JSON.parse(init?.body as string) as { domain?: string }
      if (url.includes('/domains/publish'))
        return json({
          manual: true,
          advice: { recommended: 'direct' },
          changes: [],
        })
      if (url.includes('/go-live/plan')) {
        const old = body.domain === 'old.example.com'
        return json({
          plans: [
            {
              plan_hash: body.domain,
              dns: [
                {
                  planned: old ? 'conflict' : 'created',
                  record: record('203.0.113.7'),
                  replaced: old ? [record('198.51.100.1')] : [],
                },
              ],
            },
          ],
        })
      }
      writes.push({ url, body })
      return url.split(/[/?]/).some((s) => s === 'new.example.com')
        ? json({ dns: [{ dns: 'failed', message: 'zone locked' }] })
        : json({ dns: [{ dns: 'updated' }] })
    }),
  )
}

function show(domains = ['new.example.com', 'old.example.com']) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <FixDomainsDialog
          targets={domains.map((domain) => ({ app: 'web', domain }))}
          onClose={() => undefined}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('FixDomainsDialog', () => {
  afterEach(() => {
    stepUp.between = null
    vi.unstubAllGlobals()
  })

  it('plans again when a step-up replays the tunnel write', async () => {
    let old = 'A 198.51.100.1'
    const writes: unknown[] = []
    stepUp.between = () => {
      old = 'A 198.51.100.2'
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const body = JSON.parse(init?.body as string) as { dry_run?: boolean }
        if (body.dry_run === false) {
          writes.push(body)
          return new Response(JSON.stringify({ error: 'step_up_required' }), {
            status: 403,
          })
        }
        return new Response(
          JSON.stringify({
            advice: { recommended: 'tunnel' },
            tunnel_name: 'apps',
            changes: [{ id: 'dns_record', action: 'replace', detail: old }],
            needs_confirm: ['dns_record'],
            plan_hash: old,
          }),
          { status: 200 },
        )
      }),
    )
    show(['old.example.com'])
    await screen.findByText('A 198.51.100.1')
    await userEvent.click(
      screen.getByRole('checkbox', { name: 'Select old.example.com' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Write 1 record' }),
    )
    expect(await screen.findByText(/Changed, not written/)).toBeInTheDocument()
    expect(writes).toEqual([
      expect.objectContaining({ overwrite: true, plan_hash: 'A 198.51.100.1' }),
    ])
  })

  it('leaves replacements unticked and shows their old value', async () => {
    const writes: { url: string; body: unknown }[] = []
    mockApi(writes)
    show()
    expect(
      await screen.findByText('A old.example.com -> 198.51.100.1'),
    ).toBeInTheDocument()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Write 1 record' }),
    )
    expect(await screen.findByText('zone locked')).toBeInTheDocument()
    expect(writes).toHaveLength(1)
    expect(writes[0]?.body).toMatchObject({ replace: false })
  })

  it('keeps going after a failed row and reports each result', async () => {
    const writes: { url: string; body: unknown }[] = []
    mockApi(writes)
    show()
    await screen.findByText('A old.example.com -> 198.51.100.1')
    await userEvent.click(
      screen.getByRole('checkbox', { name: 'Select old.example.com' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Write 2 records' }),
    )
    expect(await screen.findByText('1 done, 1 failed')).toBeInTheDocument()
    expect(writes[1]?.body).toMatchObject({
      replace: true,
      plan_hash: 'old.example.com',
    })
  })
})
