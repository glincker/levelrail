import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PITRRestoreHistoryTableView } from './PITRHistoryTables'
import { PointInTimeRestoreSection } from './PointInTimeRestoreSection'
import { RestoreHistoryTableView } from './RestoreHistoryTable'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('restore load errors', () => {
  it('says restore history failed to load instead of showing nothing', () => {
    renderWithQueryI18n(
      <RestoreHistoryTableView
        history={[]}
        isLoading={false}
        error={new Error('boom')}
      />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not load restore history: boom',
    )
  })

  it('says point-in-time restore history failed to load', () => {
    renderWithQueryI18n(
      <PITRRestoreHistoryTableView
        history={[]}
        isLoading={false}
        error={new Error('boom')}
      />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not load point-in-time restores: boom',
    )
  })

  it('does not offer Enable when the PITR status cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: false,
          status: 500,
          json: () => Promise.resolve({ error: 'store down' }),
        } as unknown as Response),
      ),
    )
    renderWithQueryI18n(
      <PointInTimeRestoreSection
        database={{ name: 'main', engine: 'postgres', version: '16' }}
      />,
    )
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not check whether point-in-time restore is on',
    )
    expect(
      screen.getByRole('button', { name: 'Try again' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Enable' })).toBeNull()
  })
})
