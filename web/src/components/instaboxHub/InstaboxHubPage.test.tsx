import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { planReply, stubTerminalWindow } from '../sandbox/sandboxTestKit'
import { InstaboxHubPage } from './InstaboxHubPage'

vi.mock('@tanstack/react-router', () => ({
  useRouter: () => null,
  useMatches: () => [],
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

beforeEach(stubTerminalWindow)
afterEach(() => vi.unstubAllGlobals())

const account = {
  id: 'a1',
  name: 'Main',
  provider: 'instabox',
  login: 'dev',
  created_at: '2026-12-31T10:00:00Z',
}

const box = (id: string) => ({
  id,
  name: `box-${id}`,
  state: 'running',
  created_at: '2026-12-31T10:00:00Z',
  delete_at: new Date(Date.now() + 45 * 60_000).toISOString(),
  managed: true,
})

interface Call {
  method: string
  url: string
  body: unknown
}

interface Reply {
  status: number
  body?: unknown
}

function stub(routes: Record<string, Reply>): Call[] {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push({
        method,
        url: input,
        body:
          typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      })
      const reply = routes[`${method} ${input}`]
      if (!reply) {
        return Promise.resolve(new Response('[]', { status: 200 }))
      }
      return Promise.resolve(
        new Response(
          reply.body === undefined ? null : JSON.stringify(reply.body),
          { status: reply.status },
        ),
      )
    }),
  )
  return calls
}

const ACCOUNTS = 'GET /api/v1/sandbox/accounts'
const BOXES = 'GET /api/v1/sandbox/accounts/a1/boxes'
const PLAN = 'GET /api/v1/sandbox/accounts/a1/plan'
const connected = (boxes: unknown[], plan: object = {}) => ({
  [PLAN]: { status: 200, body: { ...planReply, ...plan } },
  [ACCOUNTS]: { status: 200, body: { accounts: [account] } },
  [BOXES]: { status: 200, body: { boxes, limit: 3 } },
})

const row = (id: string) =>
  screen.findByRole('button', { name: new RegExp(`box-${id}\\s*running`) })

const TEMPLATES = 'GET /api/v1/sandbox/accounts/a1/templates'
const template = (id: string, more: object = {}) => ({
  id,
  template_id: `${id}@1`,
  version: '1',
  description: `About ${id}`,
  os: 'linux',
  default: false,
  latest: true,
  available: true,
  reason: '',
  ...more,
})

async function openNewBox() {
  const open = await screen.findByRole('button', { name: 'New box' })
  await waitFor(() => expect(open).toBeEnabled())
  await userEvent.click(open)
  return screen.findByRole('dialog')
}

describe('InstaboxHubPage', () => {
  it('connects with a name and a masked API key', async () => {
    const calls = stub({
      [ACCOUNTS]: { status: 200, body: { accounts: [] } },
      'POST /api/v1/sandbox/accounts': { status: 201, body: account },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    const key = await screen.findByLabelText('API key')
    expect(key).toHaveAttribute('type', 'password')
    expect(screen.getByRole('link', { name: /instabox\.sh/ })).toHaveAttribute(
      'href',
      'https://instabox.sh',
    )
    expect(screen.getByText(/billed by InstaBox/)).toBeInTheDocument()
    await userEvent.clear(screen.getByLabelText('Name'))
    await userEvent.type(screen.getByLabelText('Name'), 'Main')
    await userEvent.type(key, 'ibk_test')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        name: 'Main',
        provider: 'instabox',
        api_key: 'ibk_test',
      }),
    )
  })

  it('shows why a bad key was refused', async () => {
    stub({
      [ACCOUNTS]: { status: 200, body: { accounts: [] } },
      'POST /api/v1/sandbox/accounts': {
        status: 400,
        body: { error: 'InstaBox rejected this API key' },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.type(await screen.findByLabelText('API key'), 'ibk_bad')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'InstaBox rejected this API key',
    )
  })

  it('refuses a key in the wrong format without sending it', async () => {
    const calls = stub({ [ACCOUNTS]: { status: 200, body: { accounts: [] } } })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.type(await screen.findByLabelText('API key'), 'sk-wrong')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    expect(screen.getByText(/does not look like/)).toBeInTheDocument()
    expect(screen.getByLabelText('API key')).toHaveAttribute(
      'aria-invalid',
      'true',
    )
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('marks every use case as planned with no action', async () => {
    stub({ [ACCOUNTS]: { status: 200, body: { accounts: [] } } })
    renderWithQueryI18n(<InstaboxHubPage />)
    const strip = await screen.findByRole('region', {
      name: 'Where sandboxes will help',
    })
    expect(within(strip).getAllByText('Planned')).toHaveLength(4)
    expect(within(strip).queryByRole('button')).toBeNull()
    expect(within(strip).queryByRole('link')).toBeNull()
  })

  it('lists boxes with usage and a countdown', async () => {
    stub(connected([box('b1')]))
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(await row('b1')).toHaveTextContent(/4[45]m left/)
    expect(await screen.findByText('1 of 3 boxes')).toBeInTheDocument()
  })

  it('blocks a new box at the limit', async () => {
    stub(connected([box('b1'), box('b2'), box('b3')]))
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(
      await screen.findByText(/All 3 of 3 boxes are in use/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New box' })).toBeDisabled()
  })

  it('blocks a new box when the plan allows fewer than the server', async () => {
    stub(connected([box('b1')], { max_boxes: 1, boxes_in_use: 1 }))
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(
      await screen.findByText(/All 1 of 1 boxes are in use/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New box' })).toBeDisabled()
  })

  it('shows the tier and spend, and copes with missing numbers', async () => {
    stub(connected([]))
    const full = renderWithQueryI18n(<InstaboxHubPage />)
    expect(await screen.findByText(/\bFree\b/)).toBeInTheDocument()
    expect(await screen.findByText('$1.50')).toBeInTheDocument()
    full.unmount()
    stub({ ...connected([]), [PLAN]: { status: 200, body: { tier: 'pro' } } })
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(await screen.findByText(/\bPro\b/)).toBeInTheDocument()
    expect(await screen.findByText('0 of 3 boxes')).toBeInTheDocument()
    expect(screen.queryByText(/\$\d/)).toBeNull()
  })

  it('asks for a card before any command when the plan needs one', async () => {
    const calls = stub(connected([], { card_required: true }))
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(
      await screen.findByRole('link', { name: /Add a card/ }),
    ).toHaveAttribute('href', planReply.billing_url)
    await userEvent.click(screen.getByRole('button', { name: 'Examples' }))
    await userEvent.click(
      await screen.findByRole('menuitem', { name: /Look at the machine/ }),
    )
    expect(
      await screen.findByRole('button', { name: 'Run in new box' }),
    ).toBeDisabled()
    expect(screen.getByRole('button', { name: 'New box' })).toBeDisabled()
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('leaves boxes made elsewhere out of the limit', async () => {
    stub(connected([box('b1'), box('b2'), { ...box('b3'), managed: false }]))
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(await screen.findByText('2 of 3 boxes')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New box' })).toBeEnabled()
  })

  it('refuses a port the server would refuse', async () => {
    stub(connected([box('b1')]))
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    await userEvent.click(screen.getByRole('button', { name: 'Open a port' }))
    const dialog = await screen.findByRole('dialog')
    const field = within(dialog).getByRole('textbox')
    const submit = screen.getByRole('button', { name: 'Open' })
    await userEvent.type(field, '1023')
    expect(submit).toBeDisabled()
    expect(screen.getByRole('alert')).toHaveTextContent('1024 to 65535')
    await userEvent.clear(field)
    await userEvent.type(field, '1024')
    expect(submit).toBeEnabled()
  })

  it('says why the boxes could not be loaded', async () => {
    stub({
      ...connected([]),
      [BOXES]: { status: 502, body: { error: 'InstaBox is unreachable' } },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    expect(
      await screen.findByText('Could not load. InstaBox is unreachable'),
    ).toBeInTheDocument()
  })

  it('creates a box with the chosen lifetime', async () => {
    const calls = stub({
      ...connected([]),
      'POST /api/v1/sandbox/accounts/a1/boxes': {
        status: 201,
        body: box('b1'),
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    const dialog = await openNewBox()
    await userEvent.type(within(dialog).getByLabelText('Name'), 'try')
    await userEvent.click(within(dialog).getByText('4 hours'))
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Create box' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        name: 'try',
        ttl_seconds: 14400,
      }),
    )
  })

  it('deletes a box only after confirmation that shows it', async () => {
    const calls = stub({
      ...connected([box('b1')]),
      'DELETE /api/v1/sandbox/accounts/a1/boxes/b1?confirm=b1': {
        status: 204,
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    await userEvent.click(screen.getByRole('button', { name: 'Delete box-b1' }))
    const dialog = await screen
      .findByRole('alertdialog')
      .catch(() => screen.getByRole('dialog'))
    expect(dialog).toHaveTextContent('box-b1')
    expect(dialog).toHaveTextContent('running')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Delete box' }),
    )
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'DELETE')).toBe(true),
    )
  })

  it('runs a command in the chosen box and shows its exit code', async () => {
    const calls = stub({
      ...connected([box('b1')]),
      'POST /api/v1/sandbox/accounts/a1/boxes/b1/exec': {
        status: 200,
        body: {
          stdout: 'hello out',
          stderr: 'oops err',
          exit_code: 2,
          timed_out: false,
          truncated: true,
        },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    await userEvent.click(screen.getByRole('button', { name: 'Examples' }))
    await userEvent.click(
      await screen.findByRole('menuitem', { name: /Look at the machine/ }),
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Run' }))
    expect(await screen.findAllByText('Exit code 2')).not.toHaveLength(0)
    const posts = calls.filter((c) => c.method === 'POST')
    expect(posts).toHaveLength(1)
    expect(posts[0]?.url).toBe('/api/v1/sandbox/accounts/a1/boxes/b1/exec')
    expect(posts[0]?.body).toMatchObject({
      command: 'cat /etc/os-release; nproc; df -h',
    })
  })

  it('opens a port private unless public is chosen, with a warning', async () => {
    const calls = stub({
      ...connected([box('b1')]),
      'POST /api/v1/sandbox/accounts/a1/boxes/b1/ports': {
        status: 200,
        body: {
          url: 'https://p.example.test',
          access: 'private',
          token_url: 'https://p.example.test/?t=x',
        },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    await userEvent.click(screen.getByRole('button', { name: 'Open a port' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).queryByText(/Anyone on the internet/)).toBeNull()
    await userEvent.click(within(dialog).getByText('Public'))
    expect(
      within(dialog).getByText(/Anyone on the internet/),
    ).toBeInTheDocument()
    await userEvent.click(within(dialog).getByText('Private'))
    await userEvent.type(within(dialog).getByLabelText('Port'), '3000')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Open' }))
    expect(
      await within(dialog).findByRole('link', { name: /p\.example\.test/ }),
    ).toHaveAttribute('href', 'https://p.example.test/?t=x')
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      port: 3000,
      access: 'private',
    })
    await userEvent.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByText('Ports opened in this tab')).toBeInTheDocument()
    expect(document.body.innerHTML).not.toContain('?t=x')
  })

  it('asks for a card in the new box dialog', async () => {
    stub({
      ...connected([]),
      'POST /api/v1/sandbox/accounts/a1/boxes': {
        status: 402,
        body: { error: 'Add one first', code: 'card_required' },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    const dialog = await openNewBox()
    await userEvent.type(within(dialog).getByLabelText('Name'), 'try')
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Create box' }),
    )
    expect(
      await within(dialog).findByRole('link', { name: /Add a card/ }),
    ).toHaveAttribute('href', 'https://dashboard.instabox.sh/card')
  })

  it('starts a box from a chosen template and explains the others', async () => {
    const calls = stub({
      ...connected([]),
      [TEMPLATES]: {
        status: 200,
        body: {
          templates: [
            template('base', { default: true }),
            template('python'),
            template('gpu', { available: false, reason: 'plan' }),
            template('old', { latest: false }),
          ],
        },
      },
      'POST /api/v1/sandbox/accounts/a1/boxes': {
        status: 201,
        body: box('b9'),
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    const dialog = await openNewBox()
    await userEvent.type(within(dialog).getByLabelText('Name'), 'try')
    const choice = within(dialog).getByRole('combobox', { name: 'Template' })
    await waitFor(() => expect(choice).toHaveTextContent('base'))
    await userEvent.click(choice)
    const gpu = await screen.findByRole('option', { name: /gpu/ })
    expect(gpu).toHaveAttribute('aria-disabled', 'true')
    expect(gpu).toHaveTextContent('Not in your plan')
    expect(screen.queryByRole('option', { name: /old/ })).toBeNull()
    await userEvent.click(screen.getByRole('option', { name: /python/ }))
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Create box' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'POST')?.body).toMatchObject({
        name: 'try',
        template_id: 'python@1',
      }),
    )
  })

  it('falls back to a template the plan allows', async () => {
    const calls = stub({
      ...connected([]),
      [TEMPLATES]: {
        status: 200,
        body: {
          templates: [
            template('base', {
              default: true,
              available: false,
              reason: 'restricted',
            }),
            template('python'),
          ],
        },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    const dialog = await openNewBox()
    await userEvent.type(within(dialog).getByLabelText('Name'), 'try')
    await waitFor(() =>
      expect(
        within(dialog).getByRole('combobox', { name: 'Template' }),
      ).toHaveTextContent('python'),
    )
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Create box' }),
    )
    await waitFor(() =>
      expect(calls.find((c) => c.method === 'POST')?.body).toMatchObject({
        template_id: 'python@1',
      }),
    )
  })

  it('pauses a running box and shows why when that is refused', async () => {
    const calls = stub({
      ...connected([box('b1')]),
      'POST /api/v1/sandbox/accounts/a1/boxes/b1/pause': {
        status: 409,
        body: { error: 'The box is busy', code: 'operation_conflict' },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }))
    expect(await screen.findByText('The box is busy')).toBeInTheDocument()
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
  })

  it('offers to resume a paused box and runs nothing in it', async () => {
    const calls = stub({
      ...connected([{ ...box('b1'), state: 'paused' }]),
      'POST /api/v1/sandbox/accounts/a1/boxes/b1/resume': {
        status: 200,
        body: { ...box('b1'), state: 'resuming' },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(
      await screen.findByRole('button', { name: /box-b1\s*paused/ }),
    )
    expect(screen.getByText(/This box is paused/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Open a port' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Resume' }))
    await waitFor(() =>
      expect(calls.some((c) => c.url.endsWith('/b1/resume'))).toBe(true),
    )
  })

  it('reads the logs of a box made elsewhere only after a yes', async () => {
    const logs = '/api/v1/sandbox/accounts/a1/boxes/b1/logs?tail=200&confirm=b1'
    const calls = stub({
      ...connected([{ ...box('b1'), managed: false }]),
      [`GET ${logs}`]: {
        status: 200,
        body: {
          state: 'running',
          console: 'boot \u001b[31mred\u001b[2J done',
          console_truncated: true,
          console_unavailable: '',
          operations: [
            {
              type: 'create',
              state: 'failed',
              trigger: 'api',
              error_code: 'no_capacity',
              created_at: '2026-12-31T10:00:00Z',
            },
          ],
        },
      },
    })
    renderWithQueryI18n(<InstaboxHubPage />)
    await userEvent.click(await row('b1'))
    expect(screen.getByText(/created outside Levelrail/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Logs' }))
    const ask = await screen.findByRole('dialog')
    expect(calls.some((c) => c.url.includes('/logs'))).toBe(false)
    await userEvent.click(within(ask).getByRole('button', { name: 'Logs' }))
    expect(await screen.findByText('boot red done')).toBeInTheDocument()
    expect(screen.getByText(/Only the end of the console/)).toBeInTheDocument()
    expect(screen.getByText('no_capacity')).toBeInTheDocument()
  })
})
