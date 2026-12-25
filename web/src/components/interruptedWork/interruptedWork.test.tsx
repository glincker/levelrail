import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import InterruptedWorkPanel from './InterruptedWorkPanel'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const item = {
  id: 'rst_1',
  kind: 'volume_restore',
  app: 'shop',
  volume: 'uploads',
  state: 'copy_complete',
  summary: 'server text',
  was_stopped: false,
  copy_volume: 'app-shop-uploads-safety-0123456789ab',
  started_at: '2026-12-24T10:00:00Z',
  actions: [
    { action: 'put_back', text: 'put back' },
    { action: 'start', text: 'start', risk: 'half' },
  ],
  plan_hash: 'h1',
}

function stubServer(answer: () => Response) {
  const posts: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(JSON.parse(init.body as string))
        return Promise.resolve(answer())
      }
      if (url.includes('/recovery/interrupted')) {
        return Promise.resolve(json({ items: [item] }))
      }
      return Promise.resolve(
        json({
          app: 'shop',
          items: [item],
          busy: false,
          // An earlier run must not be shown as the result of this one.
          run: { id: 'old', item: 'x', action: 'start', state: 'failed' },
        }),
      )
    }),
  )
  return posts
}

async function putBack() {
  const user = userEvent.setup()
  renderWithQueryI18n(<InterruptedWorkPanel />)
  await user.click(await screen.findByRole('button', { name: /shop/ }))
  const confirm = await screen.findByRole('button', { name: 'Do it' })
  expect(confirm).toBeDisabled()
  await user.click(
    await screen.findByRole('radio', { name: /previous files back/ }),
  )
  await user.click(confirm)
}

it('sends the hash that was shown and reports this run', async () => {
  const posts = stubServer(() =>
    json({
      run: { id: 'r1', item: 'rst_1', action: 'put_back', state: 'done' },
    }),
  )
  await putBack()
  await waitFor(() =>
    expect(posts).toEqual([
      {
        id: 'rst_1',
        action: 'put_back',
        plan_hash: 'h1',
        leave_stopped: false,
      },
    ]),
  )
  expect(await screen.findByText('Done.')).toBeInTheDocument()
})

it('shows a refusal and needs a new look before the next try', async () => {
  stubServer(() => json({ error: 'this changed since it was shown' }, 409))
  await putBack()
  expect(
    await screen.findByText(/this changed since it was shown/),
  ).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Do it' })).toBeDisabled()
})
