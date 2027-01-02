import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { JobRunsPanel } from './JobRunsPanel'

const download = vi.hoisted(() => vi.fn())
vi.mock('../lib/csvExport', () => ({ downloadCsv: download }))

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

it('exports only the filtered runs and no output', async () => {
  reply(
    ['success', 'failed'].map((status, i) => ({
      id: `jr_${i}`,
      task_id: 'sct_1',
      job_name: status,
      trigger: 'schedule',
      status,
      output: 'secret output',
      started_at: '2026-08-15T03:00:00Z',
      duration_ms: 10,
      attempts: 1,
    })),
  )
  renderWithQueryI18n(<JobRunsPanel appName="demo-app" />)
  await userEvent.click(await screen.findByRole('combobox', { name: 'Status' }))
  await userEvent.click(
    await screen.findByRole('option', { name: 'Any failure' }),
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Download CSV' }),
  )

  const rows = download.mock.calls[0]?.[1] as string[][]
  expect(rows.slice(1).map((r) => r[0])).toEqual(['failed'])
  expect(rows.flat()).not.toContain('secret output')
})
