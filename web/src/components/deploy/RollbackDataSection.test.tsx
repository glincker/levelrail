import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RollbackDataSection } from './RollbackDataSection'
import type { RollbackDatabase } from '../../queries/rollbackData'

afterEach(() => vi.unstubAllGlobals())

const database = (over: Partial<RollbackDatabase> = {}): RollbackDatabase => ({
  name: 'orders-db',
  engine: 'postgres',
  verdict: 'breaking',
  reasons: [
    { object: 'column', table: 'orders', name: 'total', change: 'removed' },
  ],
  recovery: {},
  ...over,
})

async function renderSection(status: number, body: unknown) {
  const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
  vi.stubGlobal('fetch', fetchMock)
  await renderInRouter(
    <RollbackDataSection appName="api" deployId="d1" enabled />,
    createTestQueryClient(),
  )
  return fetchMock
}

const answer = (db: RollbackDatabase) => ({
  verdict: db.verdict,
  databases: [db],
})

describe('RollbackDataSection', () => {
  it('names the breaking change and offers the snapshot', async () => {
    await renderSection(
      200,
      answer(
        database({
          recovery: {
            snapshot: { deploy_id: 'd2', taken_at: '2026-12-29T10:00:00Z' },
          },
        }),
      ),
    )
    expect(
      await screen.findByText('orders-db: the old release may break'),
    ).toBeTruthy()
    expect(screen.getByText(/column orders\.total: removed/)).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Roll back with data' }),
    ).toBeTruthy()
  })

  it('links to point in time restore with the time filled in', async () => {
    await renderSection(
      200,
      answer(
        database({
          recovery: {
            point_in_time: { suggested_at: '2026-12-29T09:00:00Z' },
          },
        }),
      ),
    )
    const link = await screen.findByRole('link', {
      name: 'Restore orders-db to before the change',
    })
    expect(link.getAttribute('href')).toContain('restore_at=')
  })

  it.each([
    ['the read fails', 500, {}],
    ['the answer has no databases list', 200, { verdict: 'none' }],
    ['the verdict is new', 200, answer(database({ verdict: 'fine' as never }))],
  ])('never calls it safe when %s', async (_name, status, body) => {
    await renderSection(status, body)
    expect(await screen.findByText(/not known/i)).toBeTruthy()
    expect(screen.queryByText(/, safe/)).toBeNull()
  })

  it('says who can see hidden names and offers no check', async () => {
    await renderSection(
      200,
      answer({
        name: '',
        verdict: 'unknown',
        why: 'no_access',
        reasons: [],
        details_hidden: true,
      }),
    )
    expect(await screen.findByText(/Names are hidden/)).toBeTruthy()
    expect(screen.getByText('You cannot read this database.')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull()
  })

  it('says why it is unknown and offers no check that cannot help', async () => {
    await renderSection(
      200,
      answer(
        database({
          name: '',
          verdict: 'unknown',
          why: 'unlinked',
          env_keys: ['DATABASE_URL'],
          reasons: [],
        }),
      ),
    )
    expect(await screen.findByText(/DATABASE_URL/)).toBeTruthy()
    expect(screen.getByText('Database: not known')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull()
  })

  it('reads the schema again on demand', async () => {
    const fetchMock = await renderSection(
      200,
      answer(database({ verdict: 'unknown', reasons: [] })),
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Check now' }))
    await waitFor(() => {
      expect(fetchMock.mock.calls.at(-1)?.[0]).toBe(
        '/api/v1/apps/api/deploys/d1/rollback-data/refresh',
      )
    })
  })
})
