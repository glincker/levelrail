import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { SettingsHealthCard } from './SettingsHealthCard'

const fixes = [
  { id: 'a', title: 'Add admin', failing: true },
  { id: 'b', title: 'Disk ok', failing: false, detail: 'plenty' },
  { id: 'c', title: 'TLS ok', failing: false },
]
const refetch = vi.fn()
let query: Record<string, unknown>
vi.mock('../../queries/fixit', () => ({
  useSettingsFixes: () => query,
}))
vi.mock('../LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))
vi.mock('../fixit/FixAction', () => ({
  FixAction: ({ fix }: { fix: { title: string } }) => <div>{fix.title}</div>,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (k: string, o?: Record<string, unknown>) =>
      o ? `${k}:${JSON.stringify(o)}` : k,
  }),
}))

describe('SettingsHealthCard', () => {
  beforeEach(() => {
    query = { data: fixes, isPending: false, isError: false, refetch }
  })
  afterEach(cleanup)

  it('shows a retry, not all good, when the load fails', async () => {
    query = {
      isPending: false,
      isError: true,
      error: new Error('boom'),
      refetch,
    }
    render(<SettingsHealthCard />)
    expect(screen.queryByText('settingsHealth.allGood')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    query = {
      isPending: false,
      isError: true,
      error: new ApiError(status, 'no'),
      refetch,
    }
    const { container } = render(<SettingsHealthCard />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows failing rows first and folds passing checks until expanded', async () => {
    render(<SettingsHealthCard />)
    expect(screen.getByText('Add admin')).toBeInTheDocument()
    expect(screen.getByText(/settingsHealth.score/)).toHaveTextContent(
      '"passing":2',
    )
    expect(screen.queryByText('Disk ok')).not.toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: /settingsHealth.passingLine/ }),
    )
    expect(screen.getByText('Disk ok')).toBeInTheDocument()
    expect(screen.getByText('TLS ok')).toBeInTheDocument()
  })
})
