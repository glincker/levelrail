import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../../i18n'
import { renderWithQuery } from '../../../test/renderWithQuery'
import type { CoverageRow } from '../../../types/backupCoverage'
import RestoreFlow from './RestoreFlow'

const row: CoverageRow = {
  kind: 'database',
  name: 'orders',
  engine: 'mysql',
  state: 'verified',
  primary_action: 'restore',
  total_bytes: 1,
  backup_count: 1,
  encrypted: false,
}

const good = {
  id: 'b1',
  resource_kind: 'database',
  target_id: 't1',
  status: 'succeeded',
  size_bytes: 2048,
  started_at: '2026-03-02T09:00:00Z',
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function serve(backups: unknown, status = 200) {
  const posts: { url: string; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      if (init?.method === 'POST') {
        posts.push({
          url,
          body: typeof init.body === 'string' ? init.body : '',
        })
        return Promise.resolve(json({ id: 'r1', status: 'running' }, 202))
      }
      if (url.includes('/restore-preview')) {
        return Promise.resolve(
          json({
            size_bytes: 2048,
            taken_at: good.started_at,
            target_id: 't1',
            overwrites: 'every table in orders',
            busy: false,
          }),
        )
      }
      if (url.endsWith('/backups')) {
        return Promise.resolve(json(backups, status))
      }
      return Promise.resolve(json({ error: 'not stubbed' }, 404))
    }),
  )
  return posts
}

const renderFlow = () =>
  renderWithQuery(<RestoreFlow rows={[row]} initial={row} onClose={vi.fn()} />)

describe('RestoreFlow', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('defaults to a new copy and replaces only after the name is typed', async () => {
    const posts = serve([good])
    renderFlow()
    const copy = await screen.findByRole('button', { name: /^New copy/ })
    expect(copy).toHaveAttribute('aria-pressed', 'true')
    const replace = screen.getByRole('button', { name: /^Replace/ })
    expect(replace).toHaveAttribute('aria-pressed', 'false')

    await userEvent.click(replace)
    expect(await screen.findByText('every table in orders')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Restore' }))
    const dialog = screen.getAllByRole('dialog').at(-1)
    if (!dialog) throw new Error('confirm dialog did not open')
    const confirm = within(dialog).getByRole('button', {
      name: /restore database/i,
    })
    const name = within(dialog).getByRole('textbox')

    await userEvent.type(name, 'order')
    expect(confirm).toBeDisabled()
    expect(posts).toHaveLength(0)

    await userEvent.type(name, 's')
    await userEvent.click(confirm)
    await vi.waitFor(() => {
      expect(posts).toHaveLength(1)
    })
    expect(posts[0]?.url).toContain('/databases/orders/restore')
    expect(JSON.parse(posts[0]?.body ?? '')).toMatchObject({ backup_id: 'b1' })
  })

  it('offers no restore when no backup succeeded', async () => {
    serve([{ ...good, status: 'failed' }])
    renderFlow()
    expect(await screen.findByText(/no successful backup/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Replace/ })).toBeNull()
  })

  it('offers Retry when the history cannot load', async () => {
    serve({ error: 'boom' }, 500)
    renderFlow()
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
