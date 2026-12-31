import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import JobAlertRuleOffer from './JobAlertRuleOffer'

const channel = { id: 'chan_1', name: 'Team Slack', kind: 'slack' }

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function stubFetch(rules: unknown, channels: unknown[], status = 200) {
  const posted: unknown[] = []
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = input instanceof Request ? input.url : input.toString()
    if (url.endsWith('/notification-channels')) {
      return Promise.resolve(json(channels))
    }
    if (init?.method === 'POST') {
      posted.push(JSON.parse(init.body as string))
      return Promise.resolve(json({ id: 'rule_1', kind: 'job_failing' }, 201))
    }
    return Promise.resolve(json(rules, status))
  })
  vi.stubGlobal('fetch', fetchMock)
  return { fetchMock, posted }
}

function renderOffer() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <JobAlertRuleOffer appName="web" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('JobAlertRuleOffer', () => {
  it('creates one job_failing rule with the chosen channel', async () => {
    const { posted } = stubFetch([], [channel])
    renderOffer()
    await userEvent.click(
      await screen.findByRole('button', { name: /create the alert/i }),
    )
    await waitFor(() => {
      expect(posted).toHaveLength(1)
    })
    expect(posted[0]).toMatchObject({
      kind: 'job_failing',
      channel_id: 'chan_1',
      enabled: true,
    })
  })

  it('preselects the last used of several channels', async () => {
    window.localStorage.setItem('levelrail.lastChoice.jobAlert', 'chan_2')
    const { posted } = stubFetch(
      [],
      [channel, { id: 'chan_2', name: 'Ops', kind: 'slack' }],
    )
    renderOffer()
    await userEvent.click(
      await screen.findByRole('button', { name: /create the alert/i }),
    )
    await waitFor(() => {
      expect(posted[0]).toMatchObject({ channel_id: 'chan_2' })
    })
    window.localStorage.clear()
  })

  it('links to notification channels when there are none', async () => {
    stubFetch([], [])
    renderOffer()
    expect(await screen.findByRole('link')).toHaveAttribute(
      'href',
      '/settings/notification-channels',
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it.each([
    ['a rule already exists', [{ id: 'r', kind: 'job_failing' }], 200],
    ['alerts are not readable', { error: 'forbidden' }, 403],
  ])('stays hidden when %s', async (_name, rules, status) => {
    const { fetchMock } = stubFetch(rules, [channel], status)
    const { container } = renderOffer()
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })
})
