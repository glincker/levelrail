import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { MemoryLimit, MemoryPlanApp } from '../../queries/fleetMemory'
import { BulkMemoryDialog } from './BulkMemoryDialog'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children?: ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})

afterEach(() => vi.unstubAllGlobals())

const MIB = 1024 * 1024
const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { 'Content-Type': 'application/json' },
  })

const app = (name: string, more: Partial<MemoryPlanApp>): MemoryPlanApp => ({
  name,
  server_id: 's1',
  replicas: 1,
  editable: true,
  samples: 40,
  history_seconds: 144000,
  confidence: 'medium',
  p95_bytes: 200 * MIB,
  p99_bytes: 200 * MIB,
  peak_bytes: 200 * MIB,
  current_bytes: 150 * MIB,
  minimum_bytes: 201 * MIB,
  ...more,
})

describe('BulkMemoryDialog', () => {
  it('sends only backed or typed values and shows each answer', async () => {
    const sent: MemoryLimit[][] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method !== 'POST') {
          return Promise.resolve(
            json({
              window_seconds: 604800,
              telemetry_off: false,
              apps: [
                app('web', { suggested_bytes: 384 * MIB }),
                app('full', { suggested_bytes: 384 * MIB }),
                app('new', { confidence: 'low', code: 'not_enough_data' }),
                app('member', {
                  editable: false,
                  code: 'compose',
                  stack: 'shop',
                }),
              ],
              servers: [
                {
                  id: 's1',
                  name: 'main',
                  memory_bytes: 512 * MIB,
                  limit_bytes: 0,
                  suggested_bytes: 768 * MIB,
                  over_committed: true,
                },
              ],
            }),
          )
        }
        const { limits } = JSON.parse(init?.body as string) as {
          limits: MemoryLimit[]
        }
        sent.push(limits)
        return Promise.resolve(
          json({
            counts: {},
            results: limits.map((l) =>
              l.name === 'full'
                ? { ...l, status: 'refused', message: 'over the memory quota' }
                : {
                    ...l,
                    status: 'applied',
                    applied_live: l.name === 'web',
                    applied_replicas: 1,
                    replicas: l.name === 'web' ? 1 : 3,
                  },
            ),
          }),
        )
      }),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<BulkMemoryDialog onClose={vi.fn()} />)

    const typed = await screen.findByLabelText(
      'New memory limit for new, in MiB',
    )
    expect(typed).toHaveValue(null)
    expect(
      screen.queryByLabelText('New memory limit for member, in MiB'),
    ).toBeNull()
    expect(screen.getByText(/more than the server has/)).toBeInTheDocument()

    // A value under the server's minimum is never sent.
    await user.type(typed, '100')
    expect(
      screen.getByRole('button', { name: 'Set selected (2)' }),
    ).toBeEnabled()
    await user.clear(typed)
    await user.type(typed, '512')
    await user.click(screen.getByRole('button', { name: 'Set selected (3)' }))

    expect(await screen.findByText(/over the memory quota/)).toBeInTheDocument()
    expect(screen.getByText(/Applied to 1 of 3/)).toBeInTheDocument()
    expect(sent).toEqual([
      [
        { name: 'web', memory_bytes: 384 * MIB },
        { name: 'full', memory_bytes: 384 * MIB },
        { name: 'new', memory_bytes: 512 * MIB },
      ],
    ])
  })
})
