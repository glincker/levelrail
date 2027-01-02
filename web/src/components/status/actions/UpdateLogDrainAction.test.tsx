import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { UpdateLogDrainAction } from './UpdateLogDrainAction'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))

const splunk = {
  app_name: 'web',
  type: 'splunk',
  target: 'https://splunk.example.com',
  enabled: true,
}

// Each GET takes the next drain, the last one repeats. Returns the PUT calls.
function serve(...drains: object[]) {
  const puts: { url: string; body: unknown }[] = []
  let reads = 0
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') {
        puts.push({ url, body: JSON.parse(init.body as string) })
        return Promise.resolve(Response.json(drains[0]))
      }
      const d = drains[Math.min(reads++, drains.length - 1)]
      return Promise.resolve(Response.json(d))
    }),
  )
  return puts
}

async function open() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UpdateLogDrainAction
        item={{} as AttentionItem}
        feed={{ subject: 'web' } as unknown as AttentionFeedItem}
      />
    </QueryClientProvider>,
  )
  await userEvent.click(screen.getByRole('button'))
}

const type = async (text: string) => {
  await userEvent.type(
    await screen.findByLabelText('drainCredential.field'),
    text,
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'drainCredential.save' }),
  )
}

describe('UpdateLogDrainAction', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends only the new credential and keeps the other settings', async () => {
    const puts = serve(splunk)
    await open()
    expect(await screen.findByLabelText('drainCredential.field')).toHaveValue(
      '',
    )
    await type('new-value')
    await vi.waitFor(() => {
      expect(puts).toHaveLength(1)
    })
    expect(puts[0]).toEqual({
      url: '/api/v1/apps/web/log-drain?keep_unset=true',
      body: {
        token: 'new-value',
        expected_type: 'splunk',
        expected_target: 'https://splunk.example.com',
      },
    })
  })

  it('writes the header value of an http drain with a header', async () => {
    const puts = serve({ ...splunk, type: 'http', header_name: 'X-Key' })
    await open()
    await type('new-value')
    await vi.waitFor(() => {
      expect(puts[0]?.body).toEqual({
        header_value: 'new-value',
        expected_type: 'http',
        expected_target: 'https://splunk.example.com',
      })
    })
  })

  it('refuses when the destination changed since it was shown', async () => {
    const puts = serve(splunk, { ...splunk, target: 'https://other.test' })
    await open()
    await type('new-value')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'drainCredential.changed',
    )
    expect(puts).toHaveLength(0)
  })

  it('offers no input for a drain without a credential', async () => {
    serve({ ...splunk, type: 'syslog' })
    await open()
    expect(await screen.findByText('drainCredential.none')).toBeInTheDocument()
    expect(
      screen.queryByLabelText('drainCredential.field'),
    ).not.toBeInTheDocument()
  })
})
