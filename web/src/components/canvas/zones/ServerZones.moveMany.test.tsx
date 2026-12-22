import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { ServerZones } from './ServerZones'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useLocation: () => '/projects/p-1?view=canvas',
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
}))

const node = (id: string, name: string) => ({
  id,
  name,
  is_local: id === 'a',
  status: 'online',
  schedulable: true,
})

const preview = { stateful: false, downtime: false, allowed: true }

function stubFetch(refused?: string) {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const name = /\/(?:apps|databases)\/([^/]+)\/move/.exec(url)?.[1]
      let body: unknown = { nodes: [], pairs: [], resources: [], risks: [] }
      if (name && init?.method === 'POST') {
        posts.push(name)
        body = { id: name, status: 'succeeded', steps: [] }
      } else if (name) {
        body =
          name === refused
            ? { ...preview, allowed: false, refusal: 'beta is full' }
            : preview
      } else if (url.includes('/node-moves?')) body = []
      else if (url.includes('/node-moves/'))
        body = { status: 'succeeded', steps: [] }
      else if (url.endsWith('/api/v1/nodes'))
        body = [node('a', 'alpha'), node('b', 'beta')]
      else if (url.includes('/databases'))
        body = [{ name: 'orders', engine: 'postgres', node_id: 'a' }]
      else if (url.includes('/apps')) body = [{ name: 'api', node_id: 'a' }]
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  return posts
}

async function pickBoth() {
  renderWithQueryI18n(
    <ServerZones
      canMove
      nodes={(
        [
          ['app', 'api'],
          ['database', 'orders'],
        ] as const
      ).map(
        ([kind, label]) =>
          ({ id: `${kind}:${label}`, kind, label, status: undefined }) as never,
      )}
    />,
  )
  for (const name of ['api', 'orders']) {
    const box = await screen.findByRole('checkbox', {
      name: `Select ${name} to move together`,
    })
    box.focus()
    expect(document.activeElement).toBe(box)
    fireEvent.click(box)
  }
  expect(screen.getByText('Selected: 2')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Move together' }))
}

const row = async (name: string) =>
  within(await screen.findByRole('listitem', { name }))

afterEach(() => vi.unstubAllGlobals())

describe('moving several at once', () => {
  it('previews each, then moves databases first', async () => {
    const posts = stubFetch()
    await pickBoth()
    const start = await screen.findByRole('button', { name: 'Move 2' })
    await vi.waitFor(() => expect(start).toHaveProperty('disabled', false))
    expect(posts).toEqual([])
    fireEvent.click(start)
    expect(await (await row('api')).findByText('Moved')).toBeTruthy()
    expect((await row('orders')).getByText('Moved')).toBeTruthy()
    expect(posts).toEqual(['orders', 'api'])
  })

  it('stops at the first refusal', async () => {
    const posts = stubFetch('orders')
    await pickBoth()
    expect(await (await row('orders')).findByText('beta is full')).toBeTruthy()
    expect(
      await (
        await row('api')
      ).findByText('Will not be moved: an earlier one is refused.'),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Move 0' })).toHaveProperty(
      'disabled',
      true,
    )
    expect(posts).toEqual([])
  })
})
