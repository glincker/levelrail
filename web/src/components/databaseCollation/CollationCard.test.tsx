import { afterEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import CollationCard from './CollationCard'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const check = {
  database: 'orders',
  state: 'changed',
  indexes: 1,
  bytes: 2048,
  blocking: 0,
  leftovers: 0,
  free_bytes: 9_000_000,
  need_bytes: 8192,
  read_copies: 0,
  databases: [
    {
      name: 'orders',
      state: 'changed',
      recorded: '2.36',
      actual: '2.41',
      indexes: 1,
    },
  ],
  rebuild: [
    {
      database: 'orders',
      schema: 'public',
      table: 'users',
      index: 'users_email_key',
      bytes: 2048,
      blocking: false,
    },
  ],
  unusable: [],
  truncated: false,
  can_rebuild: true,
  plan_hash: 'h1',
  may_act: true,
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('shows old and new versions, then asks again when the plan changed', async () => {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(typeof init.body === 'string' ? init.body : '')
        return Promise.resolve(
          json({ error: 'changed', code: 'plan_changed' }, 409),
        )
      }
      return Promise.resolve(json(url.endsWith('/run') ? { run: null } : check))
    }),
  )
  renderWithQueryI18n(<CollationCard database="orders" />)
  const user = userEvent.setup()
  await user.click(
    await screen.findByRole('button', { name: 'Rebuild indexes' }),
  )
  expect(await screen.findByText('2.36')).toBeInTheDocument()
  expect(screen.getByText('2.41')).toBeInTheDocument()

  const confirm = screen.getByLabelText('Type orders to confirm')
  const start = screen
    .getAllByRole('button', { name: 'Rebuild indexes' })
    .at(-1) as HTMLElement
  expect(start).toBeDisabled()
  await user.type(confirm, 'orders')
  await user.click(start)

  expect(await screen.findByText(/changed since you opened/)).toBeVisible()
  expect(confirm).toHaveValue('')
  expect(posts).toHaveLength(1)
  expect(JSON.parse(posts[0] ?? '{}')).toMatchObject({
    plan_hash: 'h1',
    confirm: 'orders',
    allow_blocking: false,
  })
})
