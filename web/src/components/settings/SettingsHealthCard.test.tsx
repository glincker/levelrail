import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SettingsHealthCard } from './SettingsHealthCard'

const fixes = [
  { id: 'a', title: 'Add admin', failing: true },
  { id: 'b', title: 'Disk ok', failing: false, detail: 'plenty' },
  { id: 'c', title: 'TLS ok', failing: false },
]
vi.mock('../../queries/fixit', () => ({
  useSettingsFixes: () => ({ data: fixes, isPending: false }),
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
  afterEach(cleanup)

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
