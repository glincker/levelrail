import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { DatabasesI18n } from '../test/databasesI18n'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { planBulk } from '../lib/databasesFilter'
import { toItemResult } from '../queries/databasesBulk'
import { DatabasesBulkBar } from './DatabasesBulkBar'
import { BulkResultList } from './databases/BulkResultList'

vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: (a: string) => a === 'write' }),
}))

function db(over: Partial<DatabaseListEntry>): DatabaseListEntry {
  return {
    name: 'db',
    engine: 'postgres',
    version: '16',
    status: { label: 'Healthy', variant: 'success' },
    ...over,
  }
}

function renderBar(selected: DatabaseListEntry[]) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <DatabasesI18n>
        <DatabasesBulkBar selected={selected} onClear={vi.fn()} />
      </DatabasesI18n>
    </QueryClientProvider>,
  )
}

describe('DatabasesBulkBar', () => {
  it('shows the selected count in a live region and the actions', () => {
    renderBar([db({ name: 'a' }), db({ name: 'b' })])
    expect(screen.getByRole('status')).toHaveTextContent('2 selected')
    const bar = screen.getByRole('region', { name: 'Bulk actions' })
    expect(bar).toHaveTextContent('Start')
    expect(bar).toHaveTextContent('Stop')
    expect(bar).toHaveTextContent('Back up')
  })

  it('sits above the mobile tab bar below md', () => {
    renderBar([db({ name: 'a' })])
    const bar = screen.getByRole('region', { name: 'Bulk actions' })
    expect(bar.className).toContain(
      'bottom-[calc(4.5rem+env(safe-area-inset-bottom))]',
    )
    expect(bar.className).toContain(
      'md:bottom-[max(1.5rem,env(safe-area-inset-bottom))]',
    )
  })

  it('adds scroll room only while the bar shows', () => {
    const { container } = renderBar([db({ name: 'a' })])
    expect(
      container.querySelector('div[aria-hidden="true"].h-16'),
    ).not.toBeNull()
  })

  it('renders no bar when nothing is selected', () => {
    const { container } = renderBar([])
    expect(container.querySelector('div[aria-hidden="true"].h-16')).toBeNull()
    expect(screen.queryByRole('region')).toBeNull()
  })

  it('keeps the move dialog when the selection empties under it', async () => {
    const client = new QueryClient()
    const bar = (selected: DatabaseListEntry[]) => (
      <QueryClientProvider client={client}>
        <DatabasesI18n>
          <DatabasesBulkBar selected={selected} onClear={vi.fn()} />
        </DatabasesI18n>
      </QueryClientProvider>
    )
    const view = render(bar([db({ name: 'a' })]))
    fireEvent.click(screen.getByRole('button', { name: 'Move to project' }))
    await screen.findByRole('dialog')
    view.rerender(bar([]))
    expect(screen.getByRole('dialog')).toHaveTextContent('a')
  })

  it('lists failed results before successful ones', () => {
    render(
      <DatabasesI18n>
        <BulkResultList
          results={[
            { name: 'good', status: 'ok' },
            { name: 'passed-over', status: 'skipped' },
            { name: 'broken', status: 'error' },
          ]}
        />
      </DatabasesI18n>,
    )
    const rows = screen.getAllByRole('listitem').map((li) => li.textContent)
    expect(rows[0]).toContain('broken')
    expect(rows[1]).toContain('passed-over')
    expect(rows[2]).toContain('good')
  })

  it('plans skips before any call', () => {
    const plan = planBulk('backup', [
      db({ name: 'a', backup_target_id: 't1' }),
      db({ name: 'b' }),
      db({ name: 'c', suspended: true, backup_target_id: 't1' }),
    ])
    expect(plan.map((p) => p.status)).toEqual(['planned', 'skipped', 'planned'])
    expect(planBulk('start', [db({ name: 'a' })])[0]?.reason).toBe('running')
  })

  it('maps server statuses and keeps skip reason codes', () => {
    expect(
      toItemResult({ name: 'a', status: 'not_found', message: 'gone' }),
    ).toEqual({ name: 'a', status: 'notFound', reason: 'gone' })
    expect(
      toItemResult({
        name: 'b',
        status: 'skipped',
        reason: 'noBackups',
        message: 'x',
      }).reason,
    ).toBe('noBackups')
  })

  it('sends one bulk call with the typed count for stop', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            results: [
              { name: 'a', status: 'ok' },
              {
                name: 'b',
                status: 'protected',
                message: 'in protected environment',
              },
            ],
          }),
          { status: 207, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderBar([
      db({ name: 'a' }),
      db({ name: 'b' }),
      db({ name: 'c', suspended: true }),
    ])
    fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Stop 2' }))
    await waitFor(() => {
      expect(screen.getByText('Protected')).toBeInTheDocument()
    })
    const bulkCalls = (
      fetchMock.mock.calls as unknown as [string, RequestInit][]
    ).filter(([url]) => url.startsWith('/api/v1/databases/bulk'))
    expect(bulkCalls).toHaveLength(1)
    const [url, init] = bulkCalls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/databases/bulk')
    expect(JSON.parse(init.body as string)).toEqual({
      action: 'stop',
      names: ['a', 'b'],
      confirm_count: 2,
    })
    vi.unstubAllGlobals()
  })

  it('tags the selected databases through the bulk tag call', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url === '/api/v1/tags'
          ? Response.json([])
          : new Response(
              JSON.stringify({
                action: 'add',
                tag: 'prod',
                dry_run: true,
                results: [],
                counts: { would_apply: 2 },
              }),
              { headers: { 'Content-Type': 'application/json' } },
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <DatabasesBulkBar
        selected={[db({ name: 'a' }), db({ name: 'b' })]}
        onClear={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Add tag' }))
    fireEvent.change(await screen.findByRole('combobox'), {
      target: { value: 'prod' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview changes' }))
    await waitFor(() => {
      const call = (
        fetchMock.mock.calls as unknown as [string, RequestInit][]
      ).find(([url]) => url === '/api/v1/resources/tags/bulk')
      expect(JSON.parse((call?.[1].body ?? '{}') as string)).toEqual({
        action: 'add',
        tag: 'prod',
        resources: [
          { kind: 'database', name: 'a' },
          { kind: 'database', name: 'b' },
        ],
        dry_run: true,
      })
    })
    vi.unstubAllGlobals()
  })
})
