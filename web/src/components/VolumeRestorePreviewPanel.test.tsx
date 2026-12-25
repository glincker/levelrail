import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { VolumeRestorePreviewPanel } from './VolumeRestorePreviewPanel'

const preview = {
  backup_id: 'b1',
  taken_at: '2026-12-01T00:00:00Z',
  excluded_paths: ['cache'],
  add: { files: 1, bytes: 10 },
  overwrite: { files: 0, bytes: 0 },
  delete: { files: 2, bytes: 20 },
  unchanged: { files: 5, bytes: 50 },
  left_out: { files: 1, bytes: 8 },
  changes: [
    { path: 'cache/x', change: 'delete', size_bytes: 8, left_out: true },
    { path: 'old.txt', change: 'delete', size_bytes: 12 },
    { path: 'gone.txt', change: 'add', size_bytes: 10 },
  ],
  truncated: false,
  incomplete: false,
}

function answer(status: number, body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    }),
  )
}

function renderPanel() {
  renderWithQueryI18n(
    <VolumeRestorePreviewPanel appName="web" volumeName="data" backupId="b1" />,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('VolumeRestorePreviewPanel', () => {
  it('lists the changed files and warns about paths the backup left out', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => answer(200, preview)),
    )
    renderPanel()
    expect(await screen.findByText(/This backup left out cache/)).toBeVisible()
    expect(screen.getByText('old.txt')).toBeInTheDocument()
    expect(screen.getByText('gone.txt')).toBeInTheDocument()
  })

  it('reads null lists as no changes', async () => {
    const none = { files: 0, bytes: 0 }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        answer(200, {
          ...preview,
          excluded_paths: null,
          changes: null,
          add: none,
          delete: none,
        }),
      ),
    )
    renderPanel()
    expect(await screen.findByText(/already match this backup/)).toBeVisible()
  })

  it('shows the error and compares again on request', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementationOnce(() => answer(429, { error: 'busy' }))
      .mockImplementation(() => answer(200, preview))
    vi.stubGlobal('fetch', fetchMock)
    renderPanel()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Try again' }),
    )
    expect(await screen.findByText(/This backup left out cache/)).toBeVisible()
  })
})
