import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import type { NotificationChannel } from '../../types/notificationChannel'
import TestChannelsDialog from './TestChannelsDialog'

const HOOK = 'https://hooks.example.test/services/SECRET'

function channel(
  id: string,
  over: Partial<NotificationChannel> = {},
): NotificationChannel {
  return {
    id,
    name: `chan-${id}`,
    kind: 'slack',
    notify_url: `https://${id}.example.test/SECRET`,
    enabled: true,
    interactive_approvals: false,
    has_interactive_secret: false,
    notify_device_login: false,
    notify_device_login_expired: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...over,
  }
}

const five = [
  channel('a'),
  channel('b', { notify_url: HOOK }),
  channel('c'),
  channel('d', { enabled: false }),
  channel('e', { kind: 'pagerduty' }),
]

const error = (status: number, message: string) =>
  new Response(JSON.stringify({ error: message }), { status })

function fake(answers: Record<string, () => Promise<Response>> = {}) {
  const sent: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const id = /channels\/([^/]+)\/test$/.exec(url)?.[1]
      if (init?.method !== 'POST' || !id) {
        return Promise.resolve(new Response('{"fields":[]}'))
      }
      sent.push(id)
      return (
        answers[id]?.() ?? Promise.resolve(new Response(null, { status: 204 }))
      )
    }),
  )
  return sent
}

async function send(count: number) {
  const user = userEvent.setup()
  await user.click(
    await screen.findByRole('button', {
      name: `Send ${count} test messages`,
    }),
  )
  const buttons = await screen.findAllByRole('button', {
    name: `Send ${count} test messages`,
  })
  await user.click(buttons[buttons.length - 1] as HTMLElement)
  return user
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TestChannelsDialog', () => {
  it('leaves paused and pager channels out and reports each result', async () => {
    const sent = fake({
      b: () =>
        Promise.resolve(
          error(502, `test notification failed: post ${HOOK}: no such host`),
        ),
      c: () => Promise.resolve(new Response('bad gateway', { status: 502 })),
    })
    await renderInRouter(
      <TestChannelsDialog channels={five} onClose={vi.fn()} />,
    )
    expect(
      await screen.findByRole('checkbox', { name: 'chan-d' }),
    ).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'chan-e' })).not.toBeChecked()
    await send(3)
    expect(
      await screen.findByText(
        'Accepted: 1. Failed: 1. Refused: 0. Unclear: 1. Not sent: 0.',
      ),
    ).toBeInTheDocument()
    expect(sent).toEqual(['a', 'b', 'c'])
    expect(document.body.innerHTML).not.toContain('SECRET')
  })

  it('says a service timeout may have delivered', async () => {
    fake({
      a: () =>
        Promise.resolve(
          error(502, 'test notification failed: context deadline exceeded'),
        ),
    })
    await renderInRouter(
      <TestChannelsDialog channels={five} onClose={vi.fn()} />,
    )
    await send(3)
    expect(
      await screen.findByText(
        /^Unclear, the message may have arrived: test notification failed/,
      ),
    ).toBeVisible()
  })

  it('stops on a refusal to write and sends nothing more', async () => {
    const sent = fake({
      a: () => Promise.resolve(error(403, 'write ability required')),
    })
    await renderInRouter(
      <TestChannelsDialog channels={five} onClose={vi.fn()} />,
    )
    await send(3)
    expect(
      await screen.findByText(
        'Accepted: 0. Failed: 0. Refused: 1. Unclear: 0. Not sent: 2.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByText('Refused: write ability required')).toBeVisible()
    expect(sent).toEqual(['a'])
  })

  it('warns when closed during a run and then sends no more', async () => {
    let answer: (res: Response) => void = () => undefined
    const sent = fake({
      a: () =>
        new Promise<Response>((resolve) => {
          answer = resolve
        }),
    })
    const onClose = vi.fn()
    await renderInRouter(
      <TestChannelsDialog channels={five} onClose={onClose} />,
    )
    const user = await send(3)
    await user.keyboard('{Escape}')
    expect(onClose).not.toHaveBeenCalled()
    await user.click(
      await screen.findByRole('button', { name: 'Stop and leave' }),
    )
    expect(onClose).toHaveBeenCalled()
    answer(new Response(null, { status: 204 }))
    expect(
      await screen.findByText(
        'Accepted: 1. Failed: 0. Refused: 0. Unclear: 0. Not sent: 2.',
      ),
    ).toBeInTheDocument()
    expect(sent).toEqual(['a'])
  })
})
