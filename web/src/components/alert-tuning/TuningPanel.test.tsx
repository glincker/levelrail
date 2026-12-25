import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { TuningChange, TuningRow } from '@/queries/alertTuning'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import TuningPanel from './TuningPanel'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

const noisy = (id: string): TuningRow => ({
  rule_id: id,
  rule_name: `cpu ${id}`,
  kind: 'threshold',
  app: 'web',
  finding: 'noisy',
  reason: 'It fired 40 times in 7 days.',
  firings: 40,
  metric: 'cpu_percent',
  comparator: '>',
  current: { threshold: 80 },
  suggestion: {
    threshold: 80,
    for_duration: '5m0s',
    firings_now: 40,
    firings_then: 2,
  },
  actions: ['set_limit'],
})

function mockApi(rows: TuningRow[], status = 200) {
  const sent: TuningChange[][] = []
  vi.stubGlobal('fetch', (_url: string, init?: RequestInit) => {
    let body: unknown =
      status === 200 ? { days: 7, checked: 5, rows } : { error: 'no history' }
    if (init?.method === 'POST') {
      const { items } = JSON.parse(init.body as string) as {
        items: TuningChange[]
      }
      sent.push(items)
      body = {
        applied: 1,
        results: items.map((item, i) => ({
          ...item,
          rule_name: `cpu ${item.rule_id}`,
          status: i === 0 ? 'applied' : 'changed',
        })),
      }
    }
    return Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  return sent
}

describe('TuningPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says so when no rule needs tuning', async () => {
    mockApi([])
    renderWithQueryI18n(<TuningPanel />)
    expect(await screen.findByText('No rule needs tuning')).toBeTruthy()
  })

  it('offers a retry when the check failed', async () => {
    mockApi([], 501)
    renderWithQueryI18n(<TuningPanel />)
    expect(
      await screen.findByRole('button', { name: 'Try again' }),
    ).toBeTruthy()
    expect(screen.queryByText('No rule needs tuning')).toBeNull()
  })

  it('shows the plan first, reports what was kept and undoes the rest', async () => {
    const sent = mockApi([noisy('a'), noisy('b')])
    const user = userEvent.setup()
    renderWithQueryI18n(<TuningPanel />)
    await user.click(await screen.findByRole('checkbox', { name: /cpu a/ }))
    await user.click(screen.getByRole('checkbox', { name: /cpu b/ }))
    await user.click(
      screen.getByRole('button', { name: 'Review selected (2)' }),
    )
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getAllByText(/→ .* for 5m$/)).toHaveLength(2)
    expect(sent).toHaveLength(0)

    await user.click(dialog.getByRole('button', { name: 'Change limits' }))
    expect(await screen.findByText('Changed 1 of 2')).toBeTruthy()
    expect(screen.getByText(/cpu b: Changed since you looked/)).toBeTruthy()
    expect(sent[0]?.[0]).toMatchObject({
      rule_id: 'a',
      old: { threshold: 80 },
      new: { threshold: 80, for_duration: '5m0s' },
    })

    await user.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => {
      expect(sent[1]).toEqual([
        {
          rule_id: 'a',
          action: 'set_limit',
          old: { threshold: 80, for_duration: '5m0s' },
          new: { threshold: 80 },
        },
      ])
    })
  })
})
