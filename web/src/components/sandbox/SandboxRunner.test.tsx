import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { isChangingState } from '../../queries/instabox'
import { SandboxRunner } from './SandboxRunner'
import { planReply, stubTerminalWindow } from './sandboxTestKit'

beforeEach(stubTerminalWindow)
afterEach(() => vi.unstubAllGlobals())

const BASE = '/api/v1/sandbox/accounts'
const account = { id: 'a1', name: 'Main', provider: 'instabox', login: 'dev' }
const box = {
  id: 'b1',
  name: 'run-x',
  state: 'running',
  created_at: '2026-12-31T10:00:00Z',
  delete_at: new Date(Date.now() + 30 * 60_000).toISOString(),
  managed: true,
}
const output = {
  stdout: 'ran fine',
  stderr: '',
  exit_code: 0,
  timed_out: false,
  truncated: false,
}

type Reply = [status: number, body?: unknown]

function stub(routes: Record<string, Reply>) {
  const calls: { key: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const key = `${init?.method ?? 'GET'} ${input}`
      calls.push({
        key,
        body:
          typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      })
      const [status, body] = routes[key] ?? [404, { error: 'no stub' }]
      return Promise.resolve(
        new Response(body === undefined ? null : JSON.stringify(body), {
          status,
        }),
      )
    }),
  )
  return calls
}

const connected: Record<string, Reply> = {
  [`GET ${BASE}`]: [200, { accounts: [account] }],
  [`GET ${BASE}/a1/boxes`]: [200, { boxes: [], limit: 3 }],
  [`GET ${BASE}/a1/plan`]: [200, planReply],
  [`GET ${BASE}/a1/templates`]: [200, { templates: [] }],
  [`GET ${BASE}/a1/snapshots`]: [200, { snapshots: [] }],
}

async function submit() {
  const run = await screen.findByRole('button', { name: 'Run in new box' })
  await waitFor(() => expect(run).toBeEnabled())
  await userEvent.click(run)
}

describe('SandboxRunner', () => {
  it('offers to connect when there is no account', async () => {
    stub({ [`GET ${BASE}`]: [200, { accounts: [] }] })
    renderWithQueryI18n(<SandboxRunner />)
    expect(await screen.findByLabelText('API key')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Run in new box' })).toBeNull()
  })

  it('creates a box, then runs the command in it', async () => {
    const calls = stub({
      ...connected,
      [`POST ${BASE}/a1/boxes`]: [201, box],
      [`POST ${BASE}/a1/boxes/b1/exec`]: [200, output],
    })
    renderWithQueryI18n(<SandboxRunner defaultCommand="uname -a" />)
    await submit()
    expect(await screen.findAllByText('Exit code 0')).not.toHaveLength(0)
    const posts = calls.filter((c) => c.key.startsWith('POST'))
    expect(posts.map((c) => c.key)).toEqual([
      `POST ${BASE}/a1/boxes`,
      `POST ${BASE}/a1/boxes/b1/exec`,
    ])
    expect(posts[1]?.body).toMatchObject({ command: 'uname -a' })
  })

  it('shows why a box was not created and runs nothing', async () => {
    const calls = stub({
      ...connected,
      [`POST ${BASE}/a1/boxes`]: [409, { error: 'box limit reached' }],
    })
    renderWithQueryI18n(<SandboxRunner defaultCommand="uname -a" />)
    await submit()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'box limit reached',
    )
    expect(calls.some((c) => c.key.endsWith('/exec'))).toBe(false)
  })

  it('asks for a card when the provider needs one, and can be retried', async () => {
    const calls = stub({
      ...connected,
      [`POST ${BASE}/a1/boxes`]: [
        402,
        { error: 'Add one first', code: 'card_required', request_id: 'r1' },
      ],
    })
    renderWithQueryI18n(<SandboxRunner defaultCommand="uname -a" />)
    await submit()
    const alert = await screen.findByRole('alert')
    expect(
      within(alert).getByRole('link', { name: /Add a card/ }),
    ).toHaveAttribute('href', 'https://dashboard.instabox.sh/card')
    expect(alert).not.toHaveTextContent('Add one first')
    const creates = () => calls.filter((c) => c.key.startsWith('POST')).length
    expect(creates()).toBe(1)
    await userEvent.click(
      within(alert).getByRole('button', { name: 'Try the command again' }),
    )
    await waitFor(() => expect(creates()).toBe(2))
  })

  it('fills the prompt from an example without running it', async () => {
    const calls = stub(connected)
    renderWithQueryI18n(<SandboxRunner />)
    const run = await screen.findByRole('button', { name: 'Run in new box' })
    expect(run).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Examples' }))
    await userEvent.click(
      await screen.findByRole('menuitem', { name: /Look at the machine/ }),
    )
    await waitFor(() => expect(run).toBeEnabled())
    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)
  })

  it('does not run while the new box is still being created', async () => {
    const creating = { ...box, state: 'creating' }
    const calls = stub({
      ...connected,
      [`POST ${BASE}/a1/boxes`]: [201, creating],
    })
    renderWithQueryI18n(<SandboxRunner defaultCommand="uname -a" />)
    await submit()
    expect(
      await screen.findByRole('heading', { name: 'run-x' }),
    ).toBeInTheDocument()
    expect(screen.getByText('creating')).toBeInTheDocument()
    expect(calls.some((c) => c.key.endsWith('/exec'))).toBe(false)
  })

  it('deletes the box only after confirmation', async () => {
    const calls = stub({
      ...connected,
      [`POST ${BASE}/a1/boxes`]: [201, box],
      [`POST ${BASE}/a1/boxes/b1/exec`]: [200, output],
      [`DELETE ${BASE}/a1/boxes/b1?confirm=b1`]: [204],
    })
    renderWithQueryI18n(<SandboxRunner defaultCommand="uname -a" />)
    await submit()
    await screen.findAllByText('Exit code 0')
    await userEvent.click(screen.getByRole('button', { name: 'Delete run-x' }))
    const dialog = await screen
      .findByRole('alertdialog')
      .catch(() => screen.getByRole('dialog'))
    expect(dialog).toHaveTextContent('run-x')
    expect(calls.some((c) => c.key.startsWith('DELETE'))).toBe(false)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Delete box' }),
    )
    expect(
      await screen.findByRole('button', { name: 'Run in new box' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'run-x' })).toBeNull()
  })

  it('polls only for states that are still changing', () => {
    expect(
      ['creating', 'deleting', 'pausing', 'resuming'].every(isChangingState),
    ).toBe(true)
    expect(
      ['running', 'stopped', 'deleted', 'paused'].some(isChangingState),
    ).toBe(false)
  })
})
