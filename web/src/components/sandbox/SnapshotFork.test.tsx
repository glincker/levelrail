import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { SandboxRunner } from './SandboxRunner'
import { isSnapshotName } from './boxOptions'
import { planReply, stubTerminalWindow } from './sandboxTestKit'

beforeEach(stubTerminalWindow)
afterEach(() => vi.unstubAllGlobals())

const BASE = '/api/v1/sandbox/accounts'
const box = {
  id: 'b1',
  name: 'web',
  state: 'running',
  created_at: '2026-12-31T10:00:00Z',
  delete_at: new Date(Date.now() + 30 * 60_000).toISOString(),
  managed: false,
}
const snapshot = {
  id: 'sn_1',
  name: 'base',
  status: 'ready',
  source_box_id: 'b1',
  created_at: '2026-12-31T10:00:00Z',
  root_size_bytes: 1024,
  data_size_bytes: 0,
}

type Reply = [status: number, body?: unknown]

function stub(routes: Record<string, Reply>) {
  const calls: { key: string; body: unknown }[] = []
  const all: Record<string, Reply> = {
    [`GET ${BASE}`]: [200, { accounts: [{ id: 'a1', name: 'Main' }] }],
    [`GET ${BASE}/a1/boxes`]: [200, { boxes: [box], limit: 3 }],
    [`GET ${BASE}/a1/plan`]: [200, planReply],
    [`GET ${BASE}/a1/templates`]: [200, { templates: [] }],
    [`GET ${BASE}/a1/snapshots`]: [200, { snapshots: [snapshot] }],
    ...routes,
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const key = `${init?.method ?? 'GET'} ${input}`
      calls.push({
        key,
        body:
          typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      })
      const [status, body] = all[key] ?? [404, { error: 'no stub' }]
      return Promise.resolve(
        new Response(body === undefined ? null : JSON.stringify(body), {
          status,
        }),
      )
    }),
  )
  return calls
}

// A box made elsewhere asks first, then the dialog takes the name.
async function openCopy(action: 'Fork' | 'Save snapshot') {
  await userEvent.click(
    await screen.findByRole('button', { name: /web\s*running/ }),
  )
  await userEvent.click(screen.getByRole('button', { name: action }))
  const ask = await screen
    .findByRole('alertdialog')
    .catch(() => screen.getByRole('dialog'))
  await userEvent.click(within(ask).getByRole('button', { name: action }))
  return screen.findByRole('dialog', { name: /web/ })
}

describe('snapshots and fork', () => {
  it('saves a snapshot of a box made elsewhere with its id confirmed', async () => {
    const path = `POST ${BASE}/a1/boxes/b1/snapshots?confirm=b1`
    const calls = stub({ [path]: [201, snapshot] })
    renderWithQueryI18n(<SandboxRunner />)
    const dialog = await openCopy('Save snapshot')
    const submit = screen.getByRole('button', { name: 'Save snapshot' })
    expect(submit).toBeDisabled()
    await userEvent.type(within(dialog).getByRole('textbox'), 'base')
    await userEvent.click(submit)
    await waitFor(() =>
      expect(calls.find((c) => c.key === path)?.body).toEqual({ name: 'base' }),
    )
  })

  it('shows a provider limit as a plain message when a fork is refused', async () => {
    const path = `POST ${BASE}/a1/boxes/b1/fork?confirm=b1`
    const calls = stub({ [path]: [409, { error: 'box limit reached' }] })
    renderWithQueryI18n(<SandboxRunner />)
    await openCopy('Fork')
    await userEvent.click(screen.getByRole('button', { name: 'Fork' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'box limit reached',
    )
    expect(calls.find((c) => c.key === path)?.body).toEqual({
      name: '',
      ttl_seconds: 1800,
    })
  })

  it('asks before starting a snapshot of a box made elsewhere', async () => {
    const path = `POST ${BASE}/a1/boxes?confirm=sn_1`
    const calls = stub({ [path]: [409, { error: 'refused' }] })
    renderWithQueryI18n(<SandboxRunner />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'New box from this' }),
    )
    const ask = await screen
      .findByRole('alertdialog')
      .catch(() => screen.getByRole('dialog'))
    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)
    await userEvent.click(
      within(ask).getByRole('button', { name: 'New box from this' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Create box' }),
    )
    await waitFor(() => expect(calls.some((c) => c.key === path)).toBe(true))
  })

  it('makes a new box from a snapshot of our own box', async () => {
    const made = { ...box, id: 'b2', name: 'copy', managed: true }
    const calls = stub({
      [`GET ${BASE}/a1/boxes`]: [
        200,
        { boxes: [{ ...box, managed: true }], limit: 3 },
      ],
      [`POST ${BASE}/a1/boxes`]: [201, made],
    })
    renderWithQueryI18n(<SandboxRunner />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'New box from this' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Create box' }),
    )
    expect(
      await screen.findByRole('heading', { name: 'copy' }),
    ).toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('POST'))?.body).toMatchObject({
      snapshot_id: 'sn_1',
    })
  })

  it('deletes a snapshot only after confirmation', async () => {
    const path = `DELETE ${BASE}/a1/snapshots/sn_1?confirm=sn_1`
    const calls = stub({ [path]: [204] })
    renderWithQueryI18n(<SandboxRunner />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete snapshot base' }),
    )
    const dialog = await screen
      .findByRole('alertdialog')
      .catch(() => screen.getByRole('dialog'))
    expect(calls.some((c) => c.key === path)).toBe(false)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Delete snapshot' }),
    )
    await waitFor(() => expect(calls.some((c) => c.key === path)).toBe(true))
  })

  it('refuses the snapshot names the server refuses', () => {
    expect(['base', 'v1.2_a-b'].every(isSnapshotName)).toBe(true)
    expect(['', '-a', 'sn_1', 'im_x', 'a b'].some(isSnapshotName)).toBe(false)
  })
})
