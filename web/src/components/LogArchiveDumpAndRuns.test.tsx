import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { LogArchiveDumpAndRuns } from './LogArchiveDumpAndRuns'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

function reply(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
}

it('shows every run after the toggle', async () => {
  reply(
    Array.from({ length: 9 }, (_, i) => ({
      id: `r${i}`,
      app_name: 'web',
      kind: 'dump',
      status: 'success',
      lines: 1,
      objects: 1,
      bytes: 1,
      started_at: '2026-12-01T00:00:00Z',
    })),
  )
  renderWithQueryI18n(
    <LogArchiveDumpAndRuns appName="web" destinations={[]} defaultTarget="" />,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Show all (9)' }),
  )
  expect(screen.getAllByRole('listitem')).toHaveLength(9)
})
