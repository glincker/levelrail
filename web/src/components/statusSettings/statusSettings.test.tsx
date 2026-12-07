import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import {
  cleanHost,
  domainVerdict,
  shouldPollDomain,
  suggestStatusHost,
} from '../../lib/statusDomain'
import { statusPageCommands } from '../../lib/statusPageCommands'
import { STATUS_SETTINGS } from '../../lib/statusPageSettingsIndex'
import type { StatusDomain } from '../../queries/statusPageDomain'
import { StatusDomainPanel } from './StatusDomainPanel'
import { StatusLivePreview } from './StatusLivePreview'

const abilities = vi.hoisted(() => ({ root: true }))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({
    role: 'admin',
    can: (a: string) => abilities.root || a !== 'root',
  }),
}))
vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

const settings = {
  enabled: true,
  title: 'Acme',
  description: '',
  custom_domain: 'status.acme.dev',
}

const missing: StatusDomain = {
  host: 'status.acme.dev',
  enabled: true,
  ready: false,
  route: { state: 'ok' },
  dns: {
    status: 'not_resolving',
    record: {
      name: 'status.acme.dev',
      type: 'A',
      value: '203.0.113.7',
      ttl_seconds: 300,
    },
    wildcard_covered: false,
    provider: 'cloudflare',
    can_apply: true,
  },
  certificate: { state: 'failed', uploaded: false, renewable: true },
  http: { state: 'skipped' },
}

function json(body: unknown, status = 200, headers = {}) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json', ...headers },
    }),
  )
}

const calls: { url: string; body: string }[] = []

function mockApi() {
  calls.length = 0
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const body = typeof init?.body === 'string' ? init.body : ''
      calls.push({ url, body })
      if (url.endsWith('/domain/dns')) {
        return json({
          domain: settings.custom_domain,
          dns: 'preview',
          planned: 'created',
          message: 'would create the record',
        })
      }
      if (url.endsWith('refresh=true')) {
        return json({ error: 'slow down' }, 429, { 'Retry-After': '60' })
      }
      if (url.endsWith('/domain')) return json(missing)
      if (url.endsWith('/status-page')) return json(settings)
      if (url.endsWith('/preview')) {
        return json({
          title: 'Saved title',
          status: 'unknown',
          status_text: 'No data',
          components: [],
        })
      }
      return json([])
    }),
  )
}

function wrap(node: React.ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>{node}</AllI18n>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  abilities.root = true
  vi.unstubAllGlobals()
})

describe('status domain rules', () => {
  it('gives one verdict and polls only pending states', () => {
    expect(domainVerdict(missing)).toBe('dns')
    expect(shouldPollDomain(missing)).toBe(true)
    const off: StatusDomain = { ...missing, route: { state: 'off' } }
    expect(domainVerdict(off)).toBe('off')
    expect(shouldPollDomain(off)).toBe(false)
    const live: StatusDomain = {
      ...missing,
      dns: { status: 'connected', wildcard_covered: true, can_apply: false },
      certificate: { state: 'issued', uploaded: false, renewable: true },
      http: { state: 'ok' },
    }
    expect(domainVerdict(live)).toBe('live')
    expect(shouldPollDomain(live)).toBe(false)
  })

  it('suggests and cleans hostnames', () => {
    expect(suggestStatusHost('apps.acme.dev', 'dash.acme.dev')).toBe(
      'status.apps.acme.dev',
    )
    expect(suggestStatusHost(undefined, 'dash.acme.dev')).toBe(
      'status.acme.dev',
    )
    expect(suggestStatusHost(undefined, 'lab.acme.dev')).toBe(
      'status.lab.acme.dev',
    )
    expect(cleanHost(' https://Status.Acme.dev:443/x ')).toBe('status.acme.dev')
  })

  it('has commands for every indexed setting', () => {
    for (const { id } of STATUS_SETTINGS) {
      const c = statusPageCommands(id, 'lr', {
        enabled: false,
        title: 'A',
        host: '',
      })
      expect(c.view[0], id).toContain('lr status-page ')
    }
  })
})

describe('StatusDomainPanel', () => {
  it('shows the record and previews before writing DNS', async () => {
    mockApi()
    wrap(<StatusDomainPanel />)
    expect(await screen.findByDisplayValue('203.0.113.7')).toBeTruthy()
    fireEvent.click(screen.getByText('Add record with cloudflare'))
    expect(await screen.findByText('Write this record')).toBeTruthy()
    const posted = calls.filter((c) => c.url.endsWith('/domain/dns'))
    expect(posted.map((c) => c.body)).toEqual([
      '{"confirm":false,"replace":false}',
    ])
  })

  it('blocks another check after a 429', async () => {
    mockApi()
    wrap(<StatusDomainPanel />)
    const again = await screen.findByRole('button', { name: 'Check again' })
    fireEvent.click(again)
    expect((await screen.findByRole('alert')).textContent).toContain(
      'slow down',
    )
    await waitFor(() => {
      expect(again).toHaveProperty('disabled', true)
    })
  })

  it('keeps the domain read-only and root actions off for non-root', async () => {
    abilities.root = false
    mockApi()
    wrap(<StatusDomainPanel />)
    const input = await screen.findByLabelText('Subdomain for the status page')
    expect(input).toHaveProperty('readOnly', true)
    expect(
      screen.getByText('Changing the custom domain requires root.'),
    ).toBeTruthy()
    const add = await screen.findByRole('button', {
      name: 'Add record with cloudflare',
    })
    expect(add).toHaveProperty('disabled', true)
    expect(
      screen.getByRole('button', { name: 'Retry certificate' }),
    ).toHaveProperty('disabled', true)
  })
})

describe('StatusLivePreview', () => {
  it('shows the unsaved title before saving', async () => {
    mockApi()
    wrap(<StatusLivePreview settings={{ ...settings, title: 'Draft name' }} />)
    expect(await screen.findByText('No data')).toBeTruthy()
    expect(screen.getByText('Draft name')).toBeTruthy()
    expect(screen.getByText('Components you add appear here.')).toBeTruthy()
  })
})
