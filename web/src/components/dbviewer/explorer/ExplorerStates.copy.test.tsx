import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ExplorerEmpty } from './ExplorerStates'
import type { DataCopyInfo } from '../../../queries/databaseDataCopy'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../dashboard/CopyRetryDialog', () => ({
  CopyRetryDialog: () => <div>copy-dialog</div>,
}))

const failed: DataCopyInfo = {
  database: 'pg',
  status: 'failed',
  checked: 0,
  mismatched: 0,
}

describe('ExplorerEmpty copy target', () => {
  it('offers the copy form for a failed copy', async () => {
    render(<ExplorerEmpty databaseName="pg" copy={failed} />)
    fireEvent.click(screen.getByRole('button', { name: 'data.copy' }))
    expect(await screen.findByText('copy-dialog')).toBeTruthy()
  })
})
