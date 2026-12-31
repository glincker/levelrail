import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ComplianceList } from './ComplianceList'

const finding = {
  rule: 'require_read_only_root',
  code: 'policy_read_only_root_required',
  mode: 'enforce',
  message: 'the filesystem is writable',
  next_action: '',
  fix: { kind: 'read_only_root', automatic: true, restarts: true },
}

const report = {
  checked: 2,
  failing: 1,
  warning: 0,
  excepted: 0,
  apps: [
    { app: 'shop', findings: [finding] },
    {
      app: 'blog',
      findings: [
        {
          ...finding,
          mode: 'unknown',
          message: 'could not read blog',
          fix: {
            kind: 'limits',
            automatic: false,
            restarts: true,
            unavailable_reason: 'no usage data yet',
          },
        },
      ],
    },
  ],
}

let answer: object = report
let failApply = false

const fetchMock = vi.fn((url: string, init?: RequestInit) => {
  let body: unknown = []
  if (url.includes('/compliance')) body = answer
  else if (url.endsWith('/fixes')) {
    const sent = JSON.parse(init?.body as string) as { dry_run: boolean }
    if (failApply && !sent.dry_run)
      return Promise.resolve(
        new Response(JSON.stringify({ error: 'deploy locked' }), {
          status: 409,
        }),
      )
    body = {
      app: 'shop',
      code: finding.code,
      kind: 'read_only_root',
      changes: [{ field: 'read_only_root', from: 'false', to: 'true' }],
      restarts: true,
      applied: !sent.dry_run,
    }
  }
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
})

const sent = (path: string) =>
  fetchMock.mock.calls
    .filter(([url]) => url.endsWith(path))
    .map(([, init]) => JSON.parse(init?.body as string) as unknown)

async function renderList(isRoot: boolean) {
  await renderInRouter(
    <ComplianceList isRoot={isRoot} />,
    createTestQueryClient(),
  )
  await screen.findByText('the filesystem is writable')
}

beforeEach(() => {
  fetchMock.mockClear()
  answer = report
  failApply = false
  vi.stubGlobal('fetch', fetchMock)
})

describe('ComplianceList', () => {
  it('shows an unknown verdict as not checked, with why there is no fix', async () => {
    await renderList(false)
    expect(screen.getByText('Not checked')).toBeTruthy()
    expect(screen.getByText('No automatic fix: no usage data yet')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: /^Fix shop/ })).toHaveLength(1)
    expect(screen.queryByRole('button', { name: /^Fix blog/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Allow / })).toBeNull()
  })

  it('previews a fix before applying it', async () => {
    await renderList(true)
    await userEvent.click(screen.getByRole('button', { name: /^Fix shop/ }))
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('read_only_root: false to true')
    expect(sent('/fixes')).toEqual([
      { app: 'shop', code: finding.code, dry_run: true },
    ])
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Apply to 1 app' }),
    )
    await within(dialog).findByText('Applied.')
    expect(sent('/fixes')).toHaveLength(2)
  })

  it('needs a reason and a date before allowing an exception', async () => {
    await renderList(true)
    await userEvent.click(
      screen.getByRole('button', { name: /^Allow shop to skip/ }),
    )
    const dialog = await screen.findByRole('dialog')
    const submit = within(dialog).getByRole('button', { name: 'Allow' })
    expect(submit).toBeDisabled()
    await userEvent.type(within(dialog).getByLabelText('Reason'), 'migrating')
    await userEvent.click(
      within(dialog).getByRole('button', { name: '30 days' }),
    )
    await userEvent.click(submit)
    await waitFor(() => {
      expect(sent('/exceptions')).toEqual([
        expect.objectContaining({
          app: 'shop',
          rule: 'require_read_only_root',
          reason: 'migrating',
        }),
      ])
    })
  })

  it.each([
    ['says no rule is on', 0, /No rules are on/, /No open findings/],
    ['names the rule count', 3, /checked against 3 rules/, /No rules are on/],
  ])('%s', async (_name, rulesOn, shown, hidden) => {
    answer = { ...report, apps: [], rules_on: rulesOn }
    await renderInRouter(<ComplianceList isRoot />, createTestQueryClient())
    expect(await screen.findByText(shown)).toBeTruthy()
    expect(screen.queryByText(hidden)).toBeNull()
  })

  it('claims neither when the rule count is missing', async () => {
    answer = { ...report, apps: [] }
    await renderInRouter(<ComplianceList isRoot />, createTestQueryClient())
    expect(await screen.findByText(/2 apps checked/)).toBeTruthy()
    expect(screen.queryByText(/No open findings|No rules are on/)).toBeNull()
  })

  it('offers no more days than the server allows', async () => {
    answer = { ...report, exception_max_days: 14 }
    await renderList(true)
    await userEvent.click(
      screen.getByRole('button', { name: /^Allow shop to skip/ }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('button', { name: '7 days' })).toBeTruthy()
    expect(within(dialog).queryByRole('button', { name: '30 days' })).toBeNull()
    expect(within(dialog).getByLabelText('Ends on')).toHaveAttribute('max')
  })

  it('keeps the result and says in the footer that an app failed', async () => {
    failApply = true
    await renderList(true)
    await userEvent.click(screen.getByRole('button', { name: /^Fix shop/ }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(
      await within(dialog).findByRole('button', { name: 'Apply to 1 app' }),
    )
    expect(await screen.findByText('1 app failed.')).toBeTruthy()
    expect(within(dialog).getByText(/deploy locked/)).toBeTruthy()
  })

  it.each([
    ['egress_allowlist', 'Set outbound traffic for shop'],
    ['something_new', null],
  ])('offers no Fix button for %s', async (kind, link) => {
    answer = {
      ...report,
      apps: [
        {
          app: 'shop',
          findings: [{ ...finding, fix: { kind, automatic: false } }],
        },
      ],
    }
    await renderList(true)
    expect(screen.queryByRole('button', { name: /^Fix / })).toBeNull()
    expect(screen.queryByText(/fix\.kind/)).toBeNull()
    if (link) expect(screen.getByRole('link', { name: link })).toBeTruthy()
    else expect(screen.queryByRole('link')).toBeNull()
  })
})
