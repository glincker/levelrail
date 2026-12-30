import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { MigrateChecklist } from '../../queries/migrateWizard'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { MigrateChecklistCard } from './MigrateChecklistCard'

const checklist = {
  app: 'web',
  current: 'data_verified',
  progress: 0,
  total: 1,
  steps: [{ id: 'data_verified', status: 'pending' }],
} as unknown as MigrateChecklist

afterEach(() => vi.unstubAllGlobals())

describe('MigrateChecklistCard databases', () => {
  it('preticks linked databases and sends them with typed extras', async () => {
    const sent: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_url: string, init?: RequestInit) => {
        await Promise.resolve()
        if (init?.method === 'POST') {
          sent.push(JSON.parse(init.body as string))
          return new Response(JSON.stringify(checklist))
        }
        return new Response(
          JSON.stringify([
            { env_var: 'A', database_name: 'main' },
            { env_var: 'B', database_name: 'cache' },
          ]),
        )
      }),
    )
    renderWithQueryI18n(<MigrateChecklistCard checklist={checklist} />)
    fireEvent.click(await screen.findByRole('checkbox', { name: 'cache' }))
    fireEvent.change(screen.getByLabelText('Other databases to check'), {
      target: { value: 'legacy, main' },
    })
    fireEvent.click(screen.getByRole('button', { name: /complete|done/i }))
    await waitFor(() => {
      expect(sent).toEqual([
        expect.objectContaining({ databases: ['main', 'legacy'] }),
      ])
    })
  })
})
